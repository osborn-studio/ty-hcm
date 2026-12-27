// 锁内解封只按本单本版已核准的用途取用，调用方用毕立即清除，不进日志和错误信息。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// unsealLimit 一次最多解封的字段数，防止借共用口整单读取。
const unsealLimit = 12

// EntryUnseal 调用方已持锁时使用的共用解封口，缺密钥或计期依赖一律拒绝。
type EntryUnseal struct {
	Store SecretRepo // 0019 企业密钥、用途与保留期
}

// EntryUnsealQuery 一次解封的明确范围，字段一律由调用方按权限预先收窄。
type EntryUnsealQuery struct {
	Docket  *ent.HcmPerDocket // 已锁本单
	Form    EntryForm         // 已核对的当版表单
	Fields  []string          // 请求读取的字段
	Allowed []string          // 本次实际有权的字段，证件号和卡号只在其中
}

// Read 逐个打开本单当前引用的密文，未获权、跨单或已失效的字段不返回。
func (u EntryUnseal) Read(ctx context.Context, tx *ent.Tx, q EntryUnsealQuery) (map[string]string, error) {
	if ctx == nil || tx == nil || u.Store.Keys == nil || u.Store.Uses.Clock == nil || u.Store.Uses.Scopes == nil {
		return nil, errSecretFault
	}
	if err := q.check(u.Store.Keys.tenant); err != nil {
		return nil, err
	}
	keys, err := q.wanted()
	if err != nil {
		return nil, err
	}
	// 逐项独立判定，任何一项失败即整批拒绝。
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		v, err := u.read(ctx, tx, q, key)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
	return out, nil
}

// check 企业、原单、修订和填写代次必须与已锁原单及当版表单一致。
func (q EntryUnsealQuery) check(tenant int64) error {
	d := q.Docket
	if d == nil || d.Kind != "ENTRY" || d.TenantID != tenant || q.Form.Content.Revision != 0 && q.Form.Content.Revision != d.RevisionID {
		return roles.ErrForbidden
	}
	if q.Form.Target != formTarget(d) {
		return roles.ErrConflict
	}
	return nil
}

// wanted 只取请求与授权字段的交集，稳定顺序且不超过单次上限。
func (q EntryUnsealQuery) wanted() ([]string, error) {
	if len(q.Fields) == 0 {
		return nil, roles.ErrInvalid
	}
	allow := make(map[string]bool, len(q.Allowed))
	for _, key := range q.Allowed {
		allow[key] = true
	}
	seen := make(map[string]bool, len(q.Fields))
	out := make([]string, 0, len(q.Fields))
	for _, key := range q.Fields {
		// 未经授权的字段直接跳过，不降级为遮盖值。
		if !allow[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	if len(out) > unsealLimit {
		return nil, roles.ErrForbidden
	}
	return out, nil
}

// read 锁住本单该字段当前引用的密文，核用途后返回明文。
func (u EntryUnseal) read(ctx context.Context, tx *ent.Tx, q EntryUnsealQuery, key string) (string, error) {
	d := q.Docket
	ref := unsealRef(q.Form, key)
	if ref <= 0 {
		return "", roles.ErrConflict
	}
	field, item := entrySecretScope(key)
	row, err := tx.HcmPerSecret.Query().Where(s.ID(ref), s.TenantID(d.TenantID), s.CaseID(d.CaseID), s.Item(item),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return "", roles.ErrConflict
	}
	// 使用本单实际修订的材料用途，不接受其他修订的同名字段。
	if err := (entryUseCheck{u.Store, d}).require(ctx, tx, row, field); err != nil {
		return "", err
	}
	raw, err := u.Store.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return "", err
	}
	return entrySecretValue(key, raw)
}

// unsealRef 普通字段取当前引用，代录原因取表单内的独立受控引用。
func unsealRef(form EntryForm, key string) int64 {
	if key == "proxy.reason" {
		return form.Content.Reason
	}
	return form.Content.Fields[key].Ref
}

// entryUseCheck 一次解封的用途核对上下文，持锁原单一经确定不再更换。
type entryUseCheck struct {
	store  SecretRepo        // 受控密钥及计期检查
	docket *ent.HcmPerDocket // 本次已锁原单
}

// require 同一密文按该字段验证账套、公司、登记人和计期。
func (c entryUseCheck) require(ctx context.Context, tx *ent.Tx, row *ent.HcmPerSecret, field string) error {
	d := c.docket
	uses, err := c.store.Uses.readable(ctx, tx, []SecretLink{reference(row).Freeze()})
	if err != nil {
		return err
	}
	q := SecretRead{Ref: reference(row), Book: d.BookID, Scope: unsealScope(d, field)}
	share := comparisonShare(q, uses)
	// 用途必须仍开放，并绑定本单、本人和公司。
	if share == nil || !usable(share) || !viewID(share.CaseID, d.CaseID) || share.SubjectKey == nil || *share.SubjectKey != d.SubjectKey || share.CompanyKey == nil || *share.CompanyKey != d.CompanyKey {
		return roles.ErrConflict
	}
	targetGuard(tx, share)
	return nil
}

// unsealScope 普通资料随修订隔离，代录原因使用发单时已核准的独立用途。
func unsealScope(d *ent.HcmPerDocket, field string) string {
	if field == "proxy.reason" {
		return "entry/proxy"
	}
	return entryUse(d, 0, field).Scope
}

// entrySecretScope 两个卡字段共用开户行名下的同一份密文用途，证件按各自用途读取。
func entrySecretScope(key string) (string, string) {
	switch key {
	case "name":
		return key, "NAME"
	case "phone":
		return key, "PHONE"
	case "identity.number":
		return key, "ID"
	case "bank.name", "bank.number":
		return "bank.name", "CARD"
	case "proxy.reason":
		return key, "REASON"
	default:
		return key, "PROFILE"
	}
}

// entrySecretValue 只有整卡是结构化密文，证件和单值项直接返回原文。
func entrySecretValue(key string, raw []byte) (string, error) {
	if key != "bank.name" && key != "bank.number" {
		return string(raw), nil
	}
	// 整卡按当前项抽取，不把另一项带到本字段。
	var card map[string]string
	if json.Unmarshal(raw, &card) != nil {
		return "", roles.ErrInvalid
	}
	if key == "bank.name" {
		return card["name"], nil
	}
	return card["number"], nil
}
