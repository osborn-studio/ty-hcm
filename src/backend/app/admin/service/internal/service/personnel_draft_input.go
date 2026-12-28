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
	// 资料更正证明与入职材料同源，按原件上限放宽但仍严格校验唯一键。
	limit := 65536
	if r.URL.Path == "/admin/v1/enterprise-personnel-profile/identity" {
		limit = base64.StdEncoding.EncodedLen(per.MaterialLimit)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, int64(limit+1)))
	if err != nil || len(raw) > limit || !scopecatalog.ValidDocument(raw) {
		return false
	}
	// 比对规范消息及原始键值，禁止利用解析器忽略字段。
	standard, err := protojson.Marshal(in)
	if err != nil {
		return false
	}
	var a, b map[string]any
	return json.Unmarshal(raw, &a) == nil && json.Unmarshal(standard, &b) == nil && reflect.DeepEqual(a, b)
}

// validDraftInput 创建、更新和作废分别限制传入字段，版本均为十进制文本。
func validDraftInput(q *api.PersonnelDraftRequest, action string) bool {
	if !validDraftBase(q) {
		return false
	}
	if action == "CREATE" {
		return validDraftCreate(q)
	}
	// 非新建动作不再接收来源类型，且必须带齐修订定位。
	if !validDraftRevision(q) || q.Origin != "" {
		return false
	}
	if action == "SAVE" {
		return validDraftSave(q)
	}
	return validDraftTarget(q, action)
}

// validDraftBase 所有草稿动作必须指向受控来源和对象。
func validDraftBase(q *api.PersonnelDraftRequest) bool {
	return q != nil && q.SourceKey != "" && q.SourceVersion != "" && q.ObjectId != ""
}

// validDraftRevision 更新和读取必须带齐修订及十进制版本。
func validDraftRevision(q *api.PersonnelDraftRequest) bool {
	return q.RevisionId != "" && q.RevisionNo != "" && q.ExpectedVersion != ""
}

// validDraftCreate 新稿只接收受控人工来源和业务字段。
func validDraftCreate(q *api.PersonnelDraftRequest) bool {
	return q.Origin == "MANUAL" && q.RevisionId == "" && q.RevisionNo == "" && q.ExpectedVersion == "" && q.RequestId != "" && validEntryFields(q)
}

// validDraftSave 保存必须带请求号和更新掩码。
func validDraftSave(q *api.PersonnelDraftRequest) bool {
	return q.RequestId != "" && q.UpdateMask != "" && validEntryFields(q)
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
