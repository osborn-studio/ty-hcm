// 本人单项修改时只从本单已保存的合法用途取配对值，不扩大请求的写入范围。
package data

import (
	"context"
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
	if f.Stage != "SUPPLEMENT" && !(f.Stage == "FILL" && f.Mode == "SELF") {
		return values, nil
	}
	// 保持原始掩码不变，补齐后的临时副本仅用于配对校验和密封。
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

// complete 初填没有原值时须成对提供，补交不能继承另一待改项。
func (a pairReader) complete(ctx context.Context, tx *ent.Tx, v map[string]string, pair [2]string) error {
	if (v[pair[0]] == "") == (v[pair[1]] == "") {
		return nil
	}
	key := pair[0]
	if v[key] != "" {
		key = pair[1]
	}
	if err := a.checkCompanion(key); err != nil {
		return err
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

// checkCompanion 本人填写只沿用本单可编辑的已有值，退回补交只沿用未退回项。
func (a pairReader) checkCompanion(key string) error {
	f := a.form
	old := f.Content.Fields[key]
	if _, pending := f.Content.Returns[key]; pending || old.Source == "SHARED" {
		return roles.ErrForbidden
	}
	if f.Stage == "FILL" && old.Ref <= 0 {
		return roles.ErrInvalid
	}
	if (f.Stage == "FILL") != f.CanEdit(key) {
		return roles.ErrForbidden
	}
	return nil
}

// companion 只打开本公司、同一原单仍在合法使用的字段，实际整卡只取所需的一项。
func (a pairReader) companion(ctx context.Context, tx *ent.Tx, key string) (string, error) {
	raw, err := a.openField(ctx, tx, key)
	defer clear(raw)
	if err != nil {
		return "", err
	}
	return entrySecretValue(key, raw)
}

// openField 补交配对和正式建档均按本单的真实密文和未到期用途取值，调用方用毕清除。
func (a pairReader) openField(ctx context.Context, tx *ent.Tx, key string) ([]byte, error) {
	field, item := entrySecretScope(key)
	f, d := a.form, a.form.row
	row, err := tx.HcmPerSecret.Query().Where(s.ID(f.Content.Fields[key].Ref), s.TenantID(d.TenantID), s.CaseID(d.CaseID),
		s.Item(item), s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	// 使用本单实际修订的材料用途，不接受其他修订的同名字段。
	if err = (entryUseCheck{a.store, d}).require(ctx, tx, row, field); err != nil {
		return nil, err
	}
	return a.store.Keys.verify(row)
}

// keepPair 未申请变更的字段仅跟随整组引用换版，不能进入本次本人改动清单。
func (m EntryMaterials) keepPair(f *materialForm, requested map[string]string) {
	for key, ref := range m.Write.Values {
		if _, changed := requested[key]; changed {
			continue
		}
		old := f.Content.Fields[key]
		old.Unchanged = old.ChangedEdition()
		old.Ref, old.Edition = ref, old.Edition+1
		f.Content.Fields[key] = old
		delete(m.Write.Values, key)
	}
}
