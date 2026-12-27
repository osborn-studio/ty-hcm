// 填写原值在原单内按用途密封，整卡作为同一个受控版本。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
)

// sealValues 只接受核准可写的变更项，号码和类型同时更新，卡片不允许拆写。
func (m EntryMaterials) sealValues(ctx context.Context, tx *ent.Tx, f *materialForm, values map[string]string) error {
	for key, v := range values {
		if !f.CanEdit(key) || v == "" {
			return roles.ErrForbidden
		}
	}
	if err := f.checkPair(values); err != nil {
		return err
	}
	// 密封次序稳定，已经处理过的整卡第二项不重复写入。
	for _, key := range slices.Sorted(maps.Keys(values)) {
		if key == "bank.number" {
			continue
		}
		w, err := entryValue(key, values)
		if err != nil {
			return err
		}
		w.Use = entryUse(f.row, m.Command, key)
		ref, err := m.Store.Write(ctx, tx, w)
		clear(w.Plain)
		if err != nil {
			return err
		}
		m.remember(&f.Content, key, ref.Freeze(), w.Use.Scope)
	}
	return nil
}

// checkPair 改证件种类时不能把原件误作新证件，需为新证件重新上传。
func (f *materialForm) checkPair(v map[string]string) error {
	if (v["bank.name"] == "") != (v["bank.number"] == "") {
		return roles.ErrInvalid
	}
	kind := v["identity.kind"]
	if (kind == "") != (v["identity.number"] == "") {
		return roles.ErrInvalid
	}
	if kind == "" {
		return nil
	}
	o := &f.Content.Originals
	if o.Document != "" && ((o.Document == "ID") != (kind == "CN_ID") || o.Other && o.Document != kind) {
		*o = per.OriginalSet{}
		for _, field := range []per.PhotoField{per.IDName, per.IDNumber, per.IDType, per.IDExpiry} {
			prev := f.Content.Comparisons[field]
			prev.Asset = 0
			f.Content.link(field, prev)
		}
	}
	o.Document, o.Other = kind, kind != "CN_ID"
	if !o.Other {
		o.Document = "ID"
	}
	return nil
}

// entryValue 号码与姓名按 0022 的单值规范，卡片只写一份密文。
func entryValue(key string, v map[string]string) (SecretWrite, error) {
	var w SecretWrite
	switch key {
	case "identity.number":
		w.Item, w.Kind = "ID", v["identity.kind"]
	case "bank.name":
		raw, err := json.Marshal(map[string]string{"name": v[key], "number": v["bank.number"]})
		return SecretWrite{Item: "CARD", Plain: raw}, err
	case "name":
		w.Item = "NAME"
	case "identity.kind", "registration":
		w.Item = "PROFILE"
	case "phone":
		w.Item = "PHONE"
	default:
		return w, roles.ErrInvalid
	}
	w.Plain = []byte(v[key])
	return w, nil
}

// remember 证件和整卡资料与识别使用完全相同的密文定位，不以照片中的姓名替换本人。
func (m EntryMaterials) remember(c *FormContent, key string, v SecretLink, scope string) {
	m.Write.Values[key] = v.ID
	var fields []per.PhotoField
	switch key {
	case "name":
		fields = []per.PhotoField{per.IDName}
		if prev := c.Comparisons[per.CardHolder]; prev.Asset > 0 {
			c.link(per.CardHolder, prev)
		}
	case "identity.number":
		fields = []per.PhotoField{per.IDNumber}
	case "bank.name":
		fields = []per.PhotoField{per.CardBank, per.CardNumber}
		m.Write.Values["bank.number"] = v.ID
	}
	for _, field := range fields {
		c.link(field, Comparison{Asset: c.Comparisons[field].Asset, Value: v, Scope: scope})
	}
}
