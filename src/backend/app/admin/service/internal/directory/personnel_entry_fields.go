// 已核准的编辑字段由同一条原始授权确定，不能把不同授权拼成写权限。
package directory

import (
	"errors"
	"slices"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// allowedFields 任一授权都必须独立覆盖此次掩码中的全部字段。
func (e *entrySession) allowedFields(fields []string) bool {
	r := e.access
	items := personnelItems(r.cat)
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		if !ok || it.Action != "entry" || it.Profile == nil || row.ObjectID != e.input.ObjectId || row.Kind != "STORE" || row.Key != e.store {
			continue
		}
		// 目录拒绝、工资组限制和失效来源均不能提供字段资格。
		if r.proof.Denied(r.cat, it.ID, row.ObjectID) || !personnelAllowed(r.q, it, row) {
			continue
		}
		has := func(key string) bool { return !slices.Contains(it.Profile.Fields[key], "write") }
		if !slices.ContainsFunc(fields, has) {
			return true
		}
	}
	return false
}

// patchEntry 保留缺列原值，显式清空仅允许备注。
func (e *entrySession) patchEntry(dst *api.PersonnelDraftData) error {
	q := e.input
	if q.ClearNote {
		return e.patchNote(dst, nil)
	}
	if q.UpdateMask == "" && q.Data == nil {
		return nil
	}
	if q.Data == nil {
		return roles.ErrInvalid
	}
	return e.applyMask(dst)
}

// applyMask 先核整份许可，拒绝只写入部分已获权字段。
func (e *entrySession) applyMask(dst *api.PersonnelDraftData) error {
	q := e.input
	keys := strings.Split(q.UpdateMask, ",")
	if !exactEntryMask(keys, q.Data.ProtoReflect()) {
		return roles.ErrInvalid
	}
	if !e.allowedFields(keys) {
		return roles.ErrForbidden
	}
	// 只修改通过验证的字段，任一失败回滚整份申请。
	for _, key := range keys {
		if err := e.applyField(dst, key); err != nil {
			return err
		}
	}
	return nil
}

// exactEntryMask 掩码条目必须与实际业务字段一一对应。
func exactEntryMask(keys []string, data protoreflect.Message) bool {
	seen := map[string]bool{}
	for _, key := range keys {
		field := data.Descriptor().Fields().ByJSONName(key)
		if field == nil || seen[key] || !data.Has(field) {
			return false
		}
		seen[key] = true
	}
	n := 0
	data.Range(func(protoreflect.FieldDescriptor, protoreflect.Value) bool { n++; return true })
	return n == len(keys)
}

// applyField 日期按自然日验证，工号全程保持文本且拒绝掩码。
func (e *entrySession) applyField(dst *api.PersonnelDraftData, key string) error {
	data := e.input.Data.ProtoReflect()
	field := data.Descriptor().Fields().ByJSONName(key)
	raw := data.Get(field).String()
	if key == "note" {
		return e.patchNote(dst, &raw)
	}
	// 按字段类型区分日期和业务键。
	if key == "arrivalDate" {
		if _, err := per.BusinessPeriod(raw, ""); err != nil {
			return roles.ErrInvalid
		}
	} else if !matchKey(raw) || strings.ContainsAny(raw, "*•●×") || raw == "-" || raw == "--" {
		return roles.ErrInvalid
	}
	dst.ProtoReflect().Set(field, data.Get(field))
	return nil
}

// patchNote 只在明确获权后应用独立确认的原文或清空。
func (e *entrySession) patchNote(dst *api.PersonnelDraftData, value *string) error {
	patch := per.NotePatch{Value: value, Clear: e.input.ClearNote, Confirm: e.input.Confirm}
	next, err := patch.Apply(dst.GetNote(), e.allowedFields([]string{"note"}))
	if errors.Is(err, orgfacts.ErrForbidden) {
		return roles.ErrForbidden
	}
	if err != nil {
		return roles.ErrInvalid
	}
	// 确认清空时省略字段，不能把空字符串保留作真实资料。
	dst.Note = &next
	if patch.Clear {
		dst.Note = nil
	}
	return nil
}

// projectEntry 授权收窄时不能回显已无权读取的原值。
func (e *entrySession) projectEntry(reply *api.PersonnelDraftReply) {
	data := reply.Data.ProtoReflect()
	data.Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		if !e.allowedFields([]string{field.JSONName()}) {
			data.Clear(field)
		}
		return true
	})
	reply.Missing = slices.DeleteFunc(reply.Missing, func(key string) bool {
		return key != "material" && !e.allowedFields([]string{key})
	})
}
