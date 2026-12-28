// 未决同名来源仅关闭失效授权。无人可继续时用现行整组重派或暂停。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/perstore"
	"maps"
	"slices"
)

// namePoolChange 预览同时冻结来源变化和受影响的未决行。
type namePoolChange struct {
	Close   []int64  // 撤销的池号
	Sources []string // 现有合格来源摘要
	Renew   bool     // 至少一项无可沿用的来源
}

// pendingPools 同一事务批量重验同名未签署池，已签意见由整组复验处理。
func (t *approvalTicket) pendingPools(st nameRefreshState) (*namePoolChange, error) {
	d := t.owners.docket
	ids := map[int64]int32{}
	for _, r := range st.rows {
		if r.State == "PENDING" {
			ids[r.ID] = r.Generation
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	sources, err := DispatchNameReviewers(t.ctx, t.Tx, data.NameDispatch{Docket: d, Set: st.set, At: t.Now})
	if err != nil {
		return nil, err
	}
	// 顺序固定，预览不能在权限发生变化后执行旧计划。
	rows, err := t.Tx.HcmPerTaskPool.Query().Where(pool.TenantID(d.TenantID), pool.BookID(d.BookID), pool.ReviewIDIn(slices.Sorted(maps.Keys(ids))...), pool.ClosedAtIsNil()).Order(pool.ByID()).All(t.ctx)
	if err != nil {
		return nil, err
	}
	return pendingChanges(ids, rows, sources), nil
}

// pendingChanges 判断每位候选是否至少保留一份完整授权。
func pendingChanges(ids map[int64]int32, rows []*ent.HcmPerTaskPool, sources []perstore.NameSource) *namePoolChange {
	valid := map[int64]bool{}
	change := &namePoolChange{}
	for _, src := range sources {
		change.Sources = append(change.Sources, orgDigest(src))
	}
	slices.Sort(change.Sources)
	// 旧来源须逐个匹配本次实际授权，其他人的权限不能替代。
	for _, row := range rows {
		if row.Generation == ids[*row.ReviewID] && liveNamePool(row, sources) {
			valid[*row.ReviewID] = true
		} else {
			change.Close = append(change.Close, row.ID)
		}
	}
	change.Renew = len(valid) != len(ids)
	if !change.Renew && len(change.Close) == 0 {
		return nil
	}
	return change
}

// liveNamePool 成员、自然人、绑定和来源版本必须与同一份当前资格一致。
func liveNamePool(p *ent.HcmPerTaskPool, sources []perstore.NameSource) bool {
	for _, s := range sources {
		if p.PrincipalKey == nil && p.MemberID == int64(s.Actor.MemberID) && p.BindingID == s.Actor.BindingID && p.ActorKey == s.Actor.PersonKey && p.SourceKey == s.Source && p.BasisDigest == s.Digest {
			return true
		}
	}
	return false
}

// closeLostPools 保留其他来源的池号、代次及其仍合法的查看凭据。
func (in nameRefreshInput) closeLostPools(d *ent.HcmPerDocket, c *namePoolChange) error {
	n, err := in.ticket.Tx.HcmPerTaskPool.Update().Where(pool.TenantID(d.TenantID), pool.BookID(d.BookID), pool.IDIn(c.Close...), pool.ClosedAtIsNil()).
		SetClosedAt(in.at).SetUpdatedAt(in.at).AddVersion(1).Save(in.ticket.ctx)
	if err == nil && n != len(c.Close) {
		return ErrConflict
	}
	return err
}

// pendingRedispatch 只接受未决组真实失权或依据变化，不能任意覆盖仍有效的分派。
func (t *approvalTicket) pendingRedispatch(q *api.PersonnelApprovalAction, write bool, rows []*ent.HcmPerReview) (*api.PersonnelApprovalReceipt, error) {
	d := t.owners.docket
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
	st, err := in.rebuild(d, rows)
	if err != nil {
		return nil, err
	}
	if err = t.preparePendingChange(&st); err != nil {
		return nil, err
	}
	// 计划仅针对当前修订、当前代且尚有未决行的组。
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.MatchEpoch == nil || *r.MatchEpoch != d.MatchEpoch {
			return nil, ErrConflict
		}
		ids = append(ids, r.ID)
	}
	return t.confirmRedispatch(q, write, st, ids)
}

// preparePendingChange 组变化触发全组重派，原组不变时只接受确实失权的来源。
func (t *approvalTicket) preparePendingChange(st *nameRefreshState) error {
	if st.changed {
		return nil
	}
	changes, err := t.pendingPools(*st)
	if err != nil {
		return err
	}
	if changes == nil {
		return ErrConflict
	}
	st.pools = changes
	return nil
}
