// 人事草稿参数仅接受当前动作允许的 JSON 字段及原始类型。
package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"reflect"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	// 消息描述与当前接口保持一致。
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// draftBody 对照生成消息核对未知键、重复键、空值、别名和查询串覆盖。
func draftBody(ctx context.Context, in proto.Message) bool {
	r, ok := khttp.RequestFromServerContext(ctx)
	if !ok || r.Body == nil || r.URL.RawQuery != "" {
		return false
	}
	// 资料更正证明按原件上限加 JSON 开销，其他入口保留普通正文上限。
	limit := 65536
	if input, ok := in.(*api.ProfileIdentityRequest); ok && r.Method == "POST" && r.URL.Path == "/admin/v1/enterprise-personnel-profile/identity" {
		limit = base64.StdEncoding.EncodedLen(per.MaterialLimit) + 4096 + nameDocumentSize(input.NameDocument)
	}
	if q, ok := in.(*api.PersonnelApprovalAction); ok && q.Action == "REDISPATCH" {
		limit += nameDocumentSize(q.NameDocument)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, int64(limit+1)))
	if err != nil || len(raw) > limit || !scopecatalog.ValidDocument(raw) {
		return false
	}
	return exactDraftBody(in, raw)
}

// nameDocumentSize 只按实际受控证件内容补足编码体积，空件和超限件均不扩容。
func nameDocumentSize(file *api.NameDocument) int {
	n := len(file.GetContent())
	if n > per.MaterialLimit {
		return 0
	}
	return base64.StdEncoding.EncodedLen(n)
}

// exactDraftBody 比对规范消息及原始键值，禁止利用解析器忽略字段。
func exactDraftBody(in proto.Message, raw []byte) bool {
	standard, err := protojson.Marshal(in)
	if err != nil {
		return false
	}
	var a, b map[string]any
	if json.Unmarshal(raw, &a) != nil || json.Unmarshal(standard, &b) != nil {
		return false
	}
	// 只规范填写方式的既定 false 含义，未知键和其他默认值仍逐字核对。
	canonicalProxySwitch(in, a)
	return canonicalExitChange(in, a) && reflect.DeepEqual(a, b) || arrivalExplicitFalse(in, raw)
}

// canonicalProxySwitch 仅回切本人的布尔值可显式 false，不移除空值、字符串或任何其他键。
func canonicalProxySwitch(in proto.Message, raw map[string]any) {
	q, ok := in.(*api.EntryProxySwitchRequest)
	if ok && !q.GetProxy() && raw["proxy"] == false {
		delete(raw, "proxy")
	}
}

// arrivalExplicitFalse 只放行到岗亲验显式 false 布尔字段，其他入口保持原严格比对。
func arrivalExplicitFalse(in proto.Message, raw []byte) bool {
	// 只有亲验消息需要提交 match=false，其余入口不增加放行面。
	if _, ok := in.(*api.PersonnelArrivalInspect); !ok {
		return false
	}
	standard, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(in)
	if err != nil {
		return false
	}
	var a, b map[string]any
	return json.Unmarshal(raw, &a) == nil && json.Unmarshal(standard, &b) == nil && reflect.DeepEqual(a, b)
}

// validDraftInput 创建、更新和作废分别限制传入字段，版本均为十进制文本。
func validDraftInput(q *api.PersonnelDraftRequest, action string) bool {
	// 来源三类标识必填且不能为空。
	if q == nil || q.SourceKey == "" || q.SourceVersion == "" || q.ObjectId == "" {
		return false
	}
	// 页面草稿只允许沿用确认作废，不能通过旧来源读写。
	if q.Origin == "PAGE" {
		return action == "VOID" && validDraftTarget(q, action)
	}
	// 新建稿不得预填修订版本，且只能人工来源。
	if action == "CREATE" {
		return validDraftCreate(q)
	}
	// 非新建动作必须齐备原修订字段且不再传来源类型。
	if !validDraftRevision(q) {
		return false
	}
	if action == "SAVE" {
		return q.RequestId != "" && q.UpdateMask != "" && validEntryFields(q)
	}
	return validDraftTarget(q, action)
}

// validDraftCreate 新建稿只接受人工来源、明确请求号和原始字段。
func validDraftCreate(q *api.PersonnelDraftRequest) bool {
	return q.Origin == "MANUAL" && q.RequestId != "" && validEntryFields(q) &&
		q.RevisionId == "" && q.RevisionNo == "" && q.ExpectedVersion == ""
}

// validDraftRevision 非新建动作必须带齐修订编号、修订代次和页面版本。
func validDraftRevision(q *api.PersonnelDraftRequest) bool {
	return q.RevisionId != "" && q.RevisionNo != "" && q.ExpectedVersion != "" && q.Origin == ""
}

// validDraftTarget 文件、读取和作废不得夹带业务字段。
func validDraftTarget(q *api.PersonnelDraftRequest, action string) bool {
	if q.Data != nil || q.UpdateMask != "" || q.ClearNote {
		return false
	}
	if action == "UPLOAD" {
		return q.RequestId != "" && !q.Confirm
	}
	if action == "VOID" {
		return q.RequestId != "" && q.Confirm
	}
	return !q.Confirm && q.RequestId == ""
}

// validEntryFields 确认只对应单独清空备注，不能作为通用覆盖开关。
func validEntryFields(q *api.PersonnelDraftRequest) bool {
	if q.ClearNote {
		return q.Confirm && q.UpdateMask == "note" && q.Data == nil && q.RevisionId != ""
	}
	return !q.Confirm && (q.UpdateMask == "") == (q.Data == nil)
}

// protectDraft 清理部分结果并隔离材料载荷，通用恢复层不能记录原始请求。
func protectDraft[T any](result **T, failure *error) {
	if recover() != nil {
		*result = nil
		*failure = personnelFailure(errors.New("人事草稿处理异常"))
	}
}
