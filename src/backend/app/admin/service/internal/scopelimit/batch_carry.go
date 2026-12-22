// 仅在同一账套、角色、事项及原成员的有效范围内延续个人条件。
package scopelimit

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/roles"
)

// destination 旧版确定新授权，完整叶级对象必须同时通过两版上限。
type destination struct {
	row    *revision       // 原修订及本次输入
	grant  int64           // 新修订编号
	shared map[Object]bool // 共有对象
}

// targets 使用单项修订的交集规则计算迁移条件。
func (b *batch) targets(grants []*ent.HcmGrant) (map[int64]destination, error) {
	out := map[int64]destination{}
	for i, r := range b.rows {
		if r.previous == nil {
			continue
		}
		shared, err := r.intersection()
		if err != nil {
			return nil, err
		}
		// 没有交集时只撤销，不迁移。
		out[r.previous.ID] = destination{r, grants[i].ID, shared}
	}
	return out, nil
}

// transfer 按旧授权主键批量读取仍开放的当前和预约范围。
func (b *batch) transfer(grants []*ent.HcmGrant) error {
	targets, err := b.targets(grants)
	if err != nil || len(targets) == 0 {
		return err
	}
	// 只读取本批修订对应的旧范围。
	first := b.first
	var ids []int64
	for id := range targets {
		ids = append(ids, id)
	}
	rows, err := b.tx.HcmMemberScope.Query().Where(hcmmemberscope.TenantID(first.TenantID),
		hcmmemberscope.RoleID(first.RoleID), hcmmemberscope.GrantIDIn(ids...), hcmmemberscope.ValidUntilGT(first.At),
		hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(first.At))).All(b.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	return b.carryRows(rows, targets)
}

// assignments 按本批涉及的实际分配一次读取。
func (b *batch) assignments(rows []*ent.HcmMemberScope) (map[int64]*ent.HcmAssignment, error) {
	var ids []int64
	for _, r := range rows {
		ids = append(ids, r.AssignmentID)
	}
	in := b.first
	list, err := b.tx.HcmAssignment.Query().Where(hcmassignment.TenantID(in.TenantID), hcmassignment.RoleID(in.RoleID),
		hcmassignment.IDIn(ids...), hcmassignment.ValidUntilGT(in.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(in.At))).All(b.ctx)
	if err != nil {
		return nil, err
	}
	// 精确按分配主键关联。
	out := map[int64]*ent.HcmAssignment{}
	for _, a := range list {
		out[a.ID] = a
	}
	return out, nil
}

// carryRows 只迁移交集内仍获核准的条件，其他范围随旧授权关闭。
func (b *batch) carryRows(rows []*ent.HcmMemberScope, targets map[int64]destination) error {
	byID, err := b.assignments(rows)
	if err != nil {
		return err
	}
	var old []int64
	var kept []*ent.HcmMemberScopeCreate
	for _, r := range rows {
		d := targets[r.GrantID]
		if d.row == nil || d.row.BookID != r.BookID {
			return roles.ErrConflict
		}
		old = append(old, r.ID)
		// 成员分配失效或原范围超出新上限时不能延续。
		if c := d.keep(r, byID[r.AssignmentID]); c != nil {
			kept = append(kept, c)
		}
	}
	return b.replaceScopes(old, kept)
}

// replaceScopes 同一事务批量替换个人范围，保留旧记录。
func (b *batch) replaceScopes(old []int64, kept []*ent.HcmMemberScopeCreate) error {
	err := b.tx.HcmMemberScope.Update().Where(hcmmemberscope.TenantID(b.first.TenantID),
		hcmmemberscope.RoleID(b.first.RoleID), hcmmemberscope.IDIn(old...)).SetRevokedAt(b.first.At).AddVersion(1).Exec(b.ctx)
	if err != nil || len(kept) == 0 {
		return err
	}
	return b.tx.HcmMemberScope.CreateBulk(kept...).Exec(b.ctx)
}

// keep 不放宽工资组、业务日期或个人授权截止时刻。
func (d destination) keep(r *ent.HcmMemberScope, a *ent.HcmAssignment) *ent.HcmMemberScopeCreate {
	if a == nil || a.BookID != r.BookID || r.IncludeChildren || !d.shared[objectOf(r)] {
		return nil
	}
	return d.row.copyScope(r, a, d.grant)
}
