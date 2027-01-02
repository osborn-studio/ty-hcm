// 旧版列表保留零计数和空列表，新增详情字段未授权时不输出键。
package server

import (
	"encoding/json"
	stdhttp "net/http"

	"github.com/go-kratos/kratos/v2/transport/http"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// trimPage 只裁剪 JSON 应答，其他编码保持原值。
func trimPage(r *stdhttp.Request, v any) (any, error) {
	if codec, _ := http.CodecForRequest(r, "Accept"); codec.Name() != "json" {
		return v, nil
	}
	return encodePage(v)
}

// dailyJSON 仅裁剪详情扩展项，保留既有行默认值和旧客户端分页约定。
func dailyJSON(out *api.DailyRosterReply) (json.RawMessage, error) {
	// 权限轮询没有分页语义，响应仅带版本。
	if out.AccessVersion != "" && len(out.Items) == 0 {
		return protojson.Marshal(out)
	}
	raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(out)
	if err != nil {
		return nil, err
	}
	var page map[string]json.RawMessage
	if err = json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	// 列表未打开详情，不给轮询版本。
	if out.AccessVersion == "" {
		delete(page, "accessVersion")
	}
	return dailyItemsJSON(page, out)
}

// dailyItemsJSON 逐行处理新增列，分页总数仍按原值传递。
func dailyItemsJSON(page map[string]json.RawMessage, out *api.DailyRosterReply) (json.RawMessage, error) {
	var err error
	var items []map[string]json.RawMessage
	if err = json.Unmarshal(page["items"], &items); err != nil {
		return nil, err
	}
	if err = trimDailyItems(items, out); err != nil {
		return nil, err
	}
	omitPrivateEmpty(page)
	page["items"], err = json.Marshal(items)
	if err != nil {
		return nil, err
	}
	return json.Marshal(page)
}

// trimDailyItems 定位原样返回，嵌套空字段不能混入保存请求。
func trimDailyItems(items []map[string]json.RawMessage, out *api.DailyRosterReply) error {
	for n, row := range items {
		omitPrivateEmpty(row)
		if target := out.Items[n].NoteTarget; target != nil {
			raw, err := protojson.Marshal(target)
			if err != nil {
				return err
			}
			row["noteTarget"] = raw
		}
	}
	return nil
}

// omitPrivateEmpty 不删除原有字段的零值。
func omitPrivateEmpty(row map[string]json.RawMessage) {
	for _, k := range []string{"actionObjects", "noteTarget", "photoTargets", "personId", "personNo", "recordObjectId", "splitRevisions", "recordDrafts", "caseId", "employmentNo", "exportFields", "partialExportFields", "filters", "posts", "events", "salary", "salaryUnit", "currency", "masked", "photos", "noteVersion", "note", "companies", "actions", "names", "supportNames", "arrangement", "records", "recognizedValues", "cleared", "reasons"} {
		switch string(row[k]) {
		case `""`, "[]", "{}", "null":
			delete(row, k)
		}
	}
}

// encodePage 在原 Kratos 编码链内仅裁剪新增的无权字段。
func encodePage(v any) (any, error) {
	switch out := v.(type) {
	case *api.PersonnelCompareReply:
		if out.Draft != nil || out.Result != nil {
			raw, err := protojson.Marshal(out)
			return json.RawMessage(raw), err
		}
		return v, nil
		// 登记、花名册和同名核对分别裁剪其可选字段。
	case *api.PersonnelPageReply:
		return pageDraftJSON(out)
	case *api.DailyRosterReply:
		return dailyJSON(out)
	case *api.NameTaskPage, *api.NameDecisionReply, *api.NameTask:
		return nameResponse(out.(proto.Message))
	default:
		return entryResponse(v)
	}
}

// entryResponse 原核验页保留空集合与零计数。
func entryResponse(v any) (any, error) {
	switch out := v.(type) {
	case *api.EntryVerificationView:
		raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(out)
		if err != nil {
			return nil, err
		}
		// 保留旧版状态字段和空集合约定。
		var obj map[string]json.RawMessage
		if err = json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		omitPrivateEmpty(obj)
		body, err := json.Marshal(obj)
		return json.RawMessage(body), err
	case *identity.DirectoryList:
		return directoryJSON(out)
	}
	return v, nil
}

// nameResponse 列表和核对结论不能暴露详情独有的双侧字段。
func nameResponse(out proto.Message) (json.RawMessage, error) {
	raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(out)
	if err != nil {
		return nil, err
	}
	var v map[string]any
	if err = json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	omitNameFields(v)
	// 仅整理固定的三种响应结构，保留候选和原件的空列表。
	if task, ok := v["task"].(map[string]any); ok {
		omitNameFields(task)
	}
	if rows, ok := v["items"].([]any); ok {
		for _, row := range rows {
			omitNameFields(row.(map[string]any))
		}
	}
	return json.Marshal(v)
}

// omitNameFields 未授权或不可用的整项不交付。
func omitNameFields(v map[string]any) {
	for _, k := range []string{"subjectFields", "candidateFields"} {
		if fields, ok := v[k].(map[string]any); ok && len(fields) == 0 {
			delete(v, k)
		}
	}
}

// pageDraftJSON 列表保留零计数，但草稿定位须和创建回执完全相同。
func pageDraftJSON(out *api.PersonnelPageReply) (json.RawMessage, error) {
	raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(out)
	if err != nil {
		return nil, err
	}
	var page map[string]json.RawMessage
	if err = json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	return encodeDraftItems(page, out)
}

// encodeDraftItems 只调整稿件定位，其他列表列保留原有空值约定。
func encodeDraftItems(page map[string]json.RawMessage, out *api.PersonnelPageReply) (json.RawMessage, error) {
	var err error
	var rows []map[string]json.RawMessage
	if err = json.Unmarshal(page["items"], &rows); err != nil {
		return nil, err
	}
	for i, item := range out.Items {
		if item.DraftTarget == nil {
			continue
		}
		// 只序列化实际可用的草稿定位。
		rows[i]["draftTarget"], err = protojson.Marshal(item.DraftTarget)
		if err != nil {
			return nil, err
		}
	}
	page["items"], err = json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	return json.Marshal(page)
}
