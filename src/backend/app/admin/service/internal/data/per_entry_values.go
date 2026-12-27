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
	all, err := m.completeFields(ctx, tx, f, values)
	if err != nil {
		return err
	}
	if err := f.checkPair(all); err != nil {
		return err
	}
	// 密封次序稳定，已经处理过的整卡第二项不重复写入。
	for _, key := range slices.Sorted(maps.Keys(all)) {
		if key == "bank.number" || key == "identity.kind" && values[key] == "" {
			continue
		}
		if err := m.sealEntryValue(ctx, tx, f, entryInput{key, all}); err != nil {
			return err
		}
	}
	m.keepPair(f, values)
	return nil
}

// entryInput 整卡写入需同时取两个字段。
type entryInput struct {
	key    string            // 本次密封的字段组
	values map[string]string // 仅暂存经核准的资料值
}

// sealEntryValue 原值完成密封后立即清理，办理稿只登记密文定位。
func (m EntryMaterials) sealEntryValue(ctx context.Context, tx *ent.Tx, f *materialForm, input entryInput) error {
	key, values := input.key, input.values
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
	return nil
}

// checkPair 改证件种类时不能把原件误作新证件，需为新证件重新上传。
func (f *materialForm) checkPair(v map[string]string) error {
	if (v["bank.name"] == "") != (v["bank.number"] == "") {
		return roles.ErrInvalid
	}
	// 类型与号码须对应，不能在这一版本只换类型保留旧号。
	kind := v["identity.kind"]
	if (kind == "") != (v["identity.number"] == "") {
		return roles.ErrInvalid
	}
	if kind == "" {
		return nil
	}
	f.setDocument(kind)
	return nil
}

// setDocument 切换证件类别时清空与原照片绑定的逐项识别，保留待比对的实际录入值。
func (f *materialForm) setDocument(kind string) {
	o := &f.Content.Originals
	if o.Document != "" && ((o.Document == "ID") != (kind == "CN_ID") || o.Other && o.Document != kind) {
		*o = per.OriginalSet{}
		f.Content.retarget(0, per.IDName, per.IDNumber, per.IDType, per.IDExpiry)
	}
	o.Document, o.Other = kind, kind != "CN_ID"
	if !o.Other {
		o.Document = "ID"
	}
}

// entryValue 号码与姓名按 0022 的单值规范，卡片只写一份密文。
func entryValue(key string, v map[string]string) (SecretWrite, error) {
	var w SecretWrite
	switch key {
	case "identity.number":
		w.Item, w.Kind = "ID", v["identity.kind"]
		w.Plain = []byte(per.DocumentNumber(w.Kind, v[key]))
		return w, nil
	case "bank.name":
		raw, err := json.Marshal(map[string]string{"name": v[key], "number": v["bank.number"]})
		return SecretWrite{Item: "CARD", Plain: raw}, err
		// 手机、证件种类等每份密文有各自的目的和期限。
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
		// 本人姓名改变，卡面姓名比对也须换代。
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
