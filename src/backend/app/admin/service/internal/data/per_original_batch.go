// 送审和待办只批量核验受控引用，不能把工作台查询变成原件读取或按修订加锁。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// DocketOriginals 只认本修订登记的整套证件，不从未挂接或已换掉的照片推断。
func DocketOriginals(d *ent.HcmPerDocket) (per.OriginalSet, error) {
	var form struct {
		Revision  int64           `json:"revision"`  // 登记时绑定的原始修订。
		Originals per.OriginalSet `json:"originals"` // 受控槽位和不可变引用。
	}
	if d == nil || d.Kind != "ENTRY" || json.Unmarshal(d.Form, &form) != nil || form.Revision != d.RevisionID || !form.Originals.Valid("APPROVAL") {
		return per.OriginalSet{}, errSecret
	}
	if form.Originals.Other == (form.Originals.Document == "ID") {
		return per.OriginalSet{}, errSecret
	}
	return form.Originals, nil
}

// originalBatch 每件只查一次，缺件只影响其所属修订。
type originalBatch struct {
	tenant          int64                     // 当前登录企业。
	assets, secrets []int64                   // 原件与密文主键。
	sets            map[int64]per.OriginalSet // 本次合法修订的受控引用。
}

// add 不接受跨企业拼装或与修订不符的引用。
func (b *originalBatch) add(d *ent.HcmPerDocket) {
	set, err := DocketOriginals(d)
	if err != nil || d.TenantID != b.tenant {
		return
	}
	b.sets[d.RevisionID] = set
	for _, file := range set.Files {
		b.assets = append(b.assets, file.ID)
		b.secrets = append(b.secrets, file.Secret)
	}
}

// batchOriginals 在查库前收集整批引用，保留各修订自身的完整清单。
func batchOriginals(tenant int64, docs []*ent.HcmPerDocket) originalBatch {
	b := originalBatch{tenant: tenant, sets: map[int64]per.OriginalSet{}}
	for _, d := range docs {
		b.add(d)
	}
	return b
}

// CompleteSets 复用核看侧的原件、密文、用途和期限判定，不签发已看凭据。
func (r SecretRepo) CompleteSets(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) (map[int64]bool, error) {
	out := map[int64]bool{}
	if tx == nil || r.Keys == nil || r.Uses.Clock == nil || r.Uses.Scopes == nil {
		return out, nil
	}
	// 从已经锁定的登记中收齐本次需要检查的引用。
	b := batchOriginals(r.Keys.tenant, docs)
	if len(b.assets) == 0 {
		return out, nil
	}
	rows, err := b.metadata(ctx, tx, r.Uses)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		if set, ok := b.sets[d.RevisionID]; ok {
			out[d.RevisionID] = rows.complete(ctx, d, set)
		}
	}
	return out, nil
}

// metadata 不取正文，不先于审批业务锁请求原件行锁。批准时另由 ViewRepo 在同一事务锁内复核。
func (b originalBatch) metadata(ctx context.Context, tx *ent.Tx, g UseGuard) (viewRows, error) {
	var rows viewRows
	var err error
	rows.assets, err = tx.HcmPerAsset.Query().Where(a.TenantID(b.tenant), a.IDIn(b.assets...), a.SupersededAtIsNil()).All(ctx)
	if err != nil {
		return rows, err
	}
	rows.secrets, err = tx.HcmPerSecret.Query().Where(s.TenantID(b.tenant), s.IDIn(b.secrets...), s.Item("ASSET"), s.EraseState("OPEN"),
		s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).
		Select(s.FieldID, s.FieldUID, s.FieldTenantID, s.FieldItem, s.FieldVersion, s.FieldCaseID, s.FieldPersonID).All(ctx)
	if err != nil || len(rows.secrets) == 0 {
		return rows, err
	}
	rows.uses, err = b.active(ctx, tx, g, rows.links())
	return rows, err
}

// active 一次取得各密文所有份额，逐件核对混件状态与可读份额。
func (b originalBatch) active(ctx context.Context, tx *ent.Tx, g UseGuard, links []SecretLink) ([]*ent.HcmPerRetention, error) {
	scopes, err := g.Scopes(ctx, tx, links)
	if err != nil {
		return nil, err
	}
	rows, decisions, err := b.classify(ctx, tx, g.Clock)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	if len(decisions) != len(rows) {
		return nil, errSecret
	}
	return originalShares(rows, scopes, decisions, links), nil
}

// classify 一次核对全部用途。核看要求齐备，名册导出按件剔除缺少判定的行。
func (b originalBatch) classify(ctx context.Context, tx *ent.Tx, clock PurgeClock) ([]*ent.HcmPerRetention, map[PurgeUse]PurgeDecision, error) {
	rows, err := tx.HcmPerRetention.Query().Where(u.TenantID(b.tenant), u.SecretIDIn(b.secrets...)).Order(u.ByID()).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, nil, err
	}
	uses, _ := purgeUses(rows)
	decisions, err := clock.Classify(ctx, tx, uses)
	if err != nil {
		return nil, nil, errSecret
	}
	return rows, decisions, nil
}

// originalShares 不得把其他份额的额度或期限授予本件。
func originalShares(rows []*ent.HcmPerRetention, scopes map[SecretLink]per.PurgeScope, decisions map[PurgeUse]PurgeDecision, links []SecretLink) []*ent.HcmPerRetention {
	byID := map[int64][]*ent.HcmPerRetention{}
	for _, r := range rows {
		byID[r.SecretID] = append(byID[r.SecretID], r)
	}
	var active []*ent.HcmPerRetention
	for _, k := range links {
		if scope, ok := scopes[k]; ok && len(byID[k.ID]) != 0 {
			active = append(active, (useRules{scope: scope}).permitted(byID[k.ID], decisions)...)
		}
	}
	return active
}

// complete 同一修订任一份缺失、被替换、到期或归属不符均不齐备。
func (rows viewRows) complete(ctx context.Context, d *ent.HcmPerDocket, set per.OriginalSet) bool {
	f := &viewFrame{grant: per.ViewGrant{Route: per.ViewRoute{Book: d.BookID, Case: d.CaseID}}}
	var local viewRows
	local.assets, local.secrets = rows.assets, rows.secrets
	for _, u := range rows.uses {
		if u.SubjectKey != nil && *u.SubjectKey == d.SubjectKey && u.CompanyKey != nil && *u.CompanyKey == d.CompanyKey {
			local.uses = append(local.uses, u)
		}
	}
	for _, file := range set.Files {
		if _, err := local.resolve(file, f); err != nil {
			return false
		}
	}
	return f.live(ctx)
}
