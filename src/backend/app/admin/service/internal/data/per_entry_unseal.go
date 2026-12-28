// 锁内解封只按本单本版已核准的用途取用，调用方用毕立即清除，不进日志和错误信息。
package data

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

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
	keys, err := u.ready(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return map[string]string{}, nil
	}
	return u.openBatch(ctx, tx, q, keys)
}

// openBatch 仅对明确授权字段批量锁密文，整卡两个叶项共用一个用途。
func (u EntryUnseal) openBatch(ctx context.Context, tx *ent.Tx, q EntryUnsealQuery, keys []string) (map[string]string, error) {
	ids, err := q.currentRefs(keys)
	if err != nil {
		return nil, err
	}
	d := q.Docket
	rows, err := tx.HcmPerSecret.Query().Where(s.IDIn(ids...), s.TenantID(d.TenantID), s.CaseID(d.CaseID),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, roles.ErrConflict
	}
	// 先按主键归并，再一次核对本批所有用途。
	batch, links := q.groupBatch(rows)
	batch.uses, err = u.Store.Uses.readable(ctx, tx, links)
	if err != nil {
		return nil, err
	}
	return batch.values(tx, u.Store, keys)
}

// groupBatch 同一整卡密文只占用一次读用范围。
func (q EntryUnsealQuery) groupBatch(rows []*ent.HcmPerSecret) (unsealBatch, []SecretLink) {
	batch := unsealBatch{byID: map[int64]*ent.HcmPerSecret{}, query: q}
	links := make([]SecretLink, 0, len(rows))
	for _, row := range rows {
		batch.byID[row.ID] = row
		links = append(links, reference(row).Freeze())
	}
	return batch, links
}

// currentRefs 只认已锁原单的当前引用、版次和来源，不能以同版页面夹带旧字段。
func (q EntryUnsealQuery) currentRefs(keys []string) ([]int64, error) {
	var c FormContent
	if json.Unmarshal(q.Docket.Form, &c) != nil || c.Revision != q.Form.Content.Revision {
		return nil, roles.ErrConflict
	}
	ids := map[int64]bool{}
	for _, key := range keys {
		ref := unsealRef(q.Form, key)
		if ref <= 0 || ref != unsealRef(EntryForm{Content: c}, key) || c.Fields[key] != q.Form.Content.Fields[key] {
			return nil, roles.ErrConflict
		}
		ids[ref] = true
	}
	return slices.Sorted(maps.Keys(ids)), nil
}

// unsealBatch 当前事务内已经锁好的密文及用途，查询完成后按授权字段解封。
type unsealBatch struct {
	query EntryUnsealQuery            // 已核字段范围
	byID  map[int64]*ent.HcmPerSecret // 当版密文
	uses  []*ent.HcmPerRetention      // 当前使用份额
}

// values 任意一项核验失败即拒绝整批，不返回部分结果。
func (b unsealBatch) values(tx *ent.Tx, store SecretRepo, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		row := b.byID[unsealRef(b.query.Form, key)]
		field, item := entrySecretScope(key)
		if row == nil || row.Item != item {
			return nil, roles.ErrConflict
		}
		if err := (entryUseCheck{store, b.query.Docket}).check(tx, row, field, b.uses); err != nil {
			return nil, err
		}
		// 只在本项用途核准后从密文中拆值。
		value, err := openEntryValue(store, row, key)
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

// openEntryValue 密钥验证后只拆出有权字段，随即清除临时明文。
func openEntryValue(store SecretRepo, row *ent.HcmPerSecret, key string) (string, error) {
	raw, err := store.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return "", err
	}
	return entrySecretValue(key, raw)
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
	uses, err := c.store.Uses.readable(ctx, tx, []SecretLink{reference(row).Freeze()})
	if err != nil {
		return err
	}
	return c.check(tx, row, field, uses)
}

// check 成对补交和批量解封统一按已锁使用份额核对字段。
func (c entryUseCheck) check(tx *ent.Tx, row *ent.HcmPerSecret, field string, uses []*ent.HcmPerRetention) error {
	d := c.docket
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

// CurrentValues 授权交集内的普通字段走本单解封，锁内核准的共用字段走本人现值读取。
func (u EntryUnseal) CurrentValues(ctx context.Context, tx *ent.Tx, q EntryUnsealQuery) (map[string]string, error) {
	keys, err := u.ready(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	own, shared := q.currentGroups(keys)
	// 共用字段也必须是本单当前引用，且当前工作已经核实。
	if _, err = q.currentRefs(shared); err != nil {
		return nil, err
	}
	if len(shared) > 0 && !q.Form.shared {
		return nil, roles.ErrConflict
	}
	r := selfValueRead{entry: SelfEntry{Form: q.Form, Row: q.Docket}, ctx: ctx, tx: tx, store: u.Store, out: map[string]string{}}
	if err = r.own(own); err != nil {
		return nil, err
	}
	if err = r.shared(shared); err != nil {
		return nil, err
	}
	return r.out, nil
}

// currentGroups 先按字段授权收窄，再分别核对本单密文和共用现值。
func (q EntryUnsealQuery) currentGroups(keys []string) ([]string, []string) {
	own, shared := selfValueGroups(q.Form)
	filter := func(k string) bool { return !slices.Contains(keys, k) }
	own, shared = slices.DeleteFunc(own, filter), slices.DeleteFunc(shared, filter)
	return own, shared
}

// ready 密钥和使用范围缺一不可，入口不接受未持锁单据。
func (u EntryUnseal) ready(ctx context.Context, tx *ent.Tx, q EntryUnsealQuery) ([]string, error) {
	if ctx == nil || tx == nil || u.Store.Keys == nil || u.Store.Uses.Clock == nil || u.Store.Uses.Scopes == nil {
		return nil, errSecretFault
	}
	if err := q.check(u.Store.Keys.tenant); err != nil {
		return nil, err
	}
	return q.wanted()
}
