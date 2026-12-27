// 单项退回时只从本单已保存的合法用途取未退回项，不能用请求中的其他字段扩大权限。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
)

// completeFields 先验提交者实际写入的每个叶项，才允许在锁内补齐配对。
func (m EntryMaterials) completeFields(ctx context.Context, tx *ent.Tx, f *materialForm, values map[string]string) (map[string]string, error) {
	for key, text := range values {
		if !f.CanEdit(key) || text == "" {
			return nil, roles.ErrForbidden
		}
	}
	if f.Stage != "SUPPLEMENT" {
		return values, nil
	}
	// 普通填写仍要求完整提交，仅退回一项时另一项不得从页面传入。
	out := maps.Clone(values)
	a := pairReader{m.Store, f}
	if err := a.complete(ctx, tx, out, [2]string{"identity.kind", "identity.number"}); err != nil {
		return nil, err
	}
	if err := a.complete(ctx, tx, out, [2]string{"bank.name", "bank.number"}); err != nil {
		return nil, err
	}
	return out, nil
}

// pairReader 当前已核准本人填写的密封表单。
type pairReader struct {
	store SecretRepo    // 受控密钥及计期检查
	form  *materialForm // 已核对原单和填写代次
}

// complete 双项都开放时仍需完整提交，不能借单项退回继承另一待改项。
func (a pairReader) complete(ctx context.Context, tx *ent.Tx, v map[string]string, pair [2]string) error {
	if (v[pair[0]] == "") == (v[pair[1]] == "") {
		return nil
	}
	key := pair[0]
	if v[key] != "" {
		key = pair[1]
	}
	f := a.form
	if _, pending := f.Content.Returns[key]; pending || f.CanEdit(key) || f.Content.Fields[key].Source == "SHARED" {
		return roles.ErrForbidden
	}
	// 从本单密文中取值，空值或以前未保存的配对项不能放行。
	val, err := a.companion(ctx, tx, key)
	if err != nil {
		return err
	}
	if val == "" {
		return roles.ErrConflict
	}
	v[key] = val
	return nil
}

// companion 只打开本公司、同一原单仍在合法使用的字段，实际整卡只取所需的一项。
func (a pairReader) companion(ctx context.Context, tx *ent.Tx, key string) (string, error) {
	raw, err := a.openField(ctx, tx, key)
	defer clear(raw)
	if err != nil {
		return "", err
	}
	return pairValue(key, raw)
}

// openField 补交配对和正式建档均按本单的真实密文和未到期用途取值，调用方用毕清除。
func (a pairReader) openField(ctx context.Context, tx *ent.Tx, key string) ([]byte, error) {
	field, item := pairScope(key)
	f, d := a.form, a.form.row
	row, err := tx.HcmPerSecret.Query().Where(s.ID(f.Content.Fields[key].Ref), s.TenantID(d.TenantID), s.CaseID(d.CaseID),
		s.Item(item), s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	// 使用本单实际修订的材料用途，不接受其他修订的同名字段。
	if err = a.requireUse(ctx, tx, row, field); err != nil {
		return nil, err
	}
	return a.store.Keys.verify(row)
}

// pairScope 两个卡字段共用开户行名下的同一份密文用途，证件按各自用途读取。
func pairScope(key string) (string, string) {
	switch key {
	case "name":
		return key, "NAME"
	case "phone":
		return key, "PHONE"
	case "identity.number":
		return key, "ID"
	case "bank.name", "bank.number":
		return "bank.name", "CARD"
	default:
		return key, "PROFILE"
	}
}

// requireUse 同一密文按该字段验证账套、公司、登记人和计期。
func (a pairReader) requireUse(ctx context.Context, tx *ent.Tx, row *ent.HcmPerSecret, field string) error {
	d := a.form.row
	uses, err := a.store.Uses.readable(ctx, tx, []SecretLink{reference(row).Freeze()})
	if err != nil {
		return err
	}
	q := SecretRead{Ref: reference(row), Book: d.BookID, Scope: entryUse(d, 0, field).Scope}
	u := comparisonShare(q, uses)
	if u == nil || !usable(u) || !viewID(u.CaseID, d.CaseID) || u.SubjectKey == nil || *u.SubjectKey != d.SubjectKey || u.CompanyKey == nil || *u.CompanyKey != d.CompanyKey {
		return roles.ErrConflict
	}
	targetGuard(tx, u)
	return nil
}

// pairValue 整卡保持同一密封版本，证件则按字段分别保存。
func pairValue(key string, raw []byte) (string, error) {
	if key == "identity.kind" || key == "identity.number" {
		return string(raw), nil
	}
	var card map[string]string
	if json.Unmarshal(raw, &card) != nil {
		return "", roles.ErrInvalid
	}
	if key == "bank.name" {
		return card["name"], nil
	}
	return card["number"], nil
}

// keepPair 未申请变更的字段仅跟随整组引用换版，不能进入本次本人改动清单。
func (m EntryMaterials) keepPair(f *materialForm, requested map[string]string) {
	for key, ref := range m.Write.Values {
		if _, changed := requested[key]; changed {
			continue
		}
		old := f.Content.Fields[key]
		old.Ref, old.Edition = ref, old.Edition+1
		f.Content.Fields[key] = old
		delete(m.Write.Values, key)
	}
}
