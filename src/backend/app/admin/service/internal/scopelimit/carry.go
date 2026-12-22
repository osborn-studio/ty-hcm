// 仅在同角色、同账套、同一业务授权的新旧修订之间迁移成员范围。
package scopelimit

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// carry 先取旧行再整批关闭，随后插入新授权仍保留的范围。
func (s *revision) carry(grantID int64) error {
	if s.previous == nil {
		return nil
	}
	where := s.openScopes()
	rows, err := s.tx.HcmMemberScope.Query().Where(where...).All(s.ctx)
	// 无范围时不自动给任何成员授权。
	if err != nil || len(rows) == 0 {
		return err
	}
	if err = s.tx.HcmMemberScope.Update().Where(where...).SetRevokedAt(s.At).AddVersion(1).Exec(s.ctx); err != nil {
		return err
	}
	// 逐成员保留原范围，不能在不同成员之间迁移。
	shared, err := s.intersection()
	if err != nil || len(shared) == 0 {
		return err
	}
	return s.appendKept(rows, shared, grantID)
}

// openScopes 撤下当前和预约范围，不延后历史行的失效时刻。
func (s *revision) openScopes() []predicate.HcmMemberScope {
	return []predicate.HcmMemberScope{
		hcmmemberscope.TenantID(s.TenantID), hcmmemberscope.BookID(s.BookID), hcmmemberscope.RoleID(s.RoleID),
		hcmmemberscope.GrantID(s.previous.ID), hcmmemberscope.ValidUntilGT(s.At),
		hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(s.At))}
}

// appendKept 循环仅组装待写行，数据库批量写入。
func (s *revision) appendKept(rows []*ent.HcmMemberScope, allowed map[Object]bool, grantID int64) error {
	// 先载入同账套、同角色的分配，不能复制已失效的关系。
	assignments, err := s.loadAssignments()
	if err != nil {
		return err
	}
	// 上限、范围、分配及时间全部成立时才加入批量写入。
	batch := make([]*ent.HcmMemberScopeCreate, 0, len(rows))
	for _, r := range rows {
		// 未核准对象、来源版本变化或旧的整棵组织树均不迁移。
		a := assignments[r.AssignmentID]
		if a == nil || r.IncludeChildren || !allowed[objectOf(r)] {
			continue
		}
		// 已经结束或尚未生效就被撤销的行不再复制。
		if b := s.copyScope(r, a, grantID); b != nil {
			batch = append(batch, b)
		}
	}
	// 空交集不创建新行。
	if len(batch) == 0 {
		return nil
	}
	return s.tx.HcmMemberScope.CreateBulk(batch...).Exec(s.ctx)
}

// objectOf 工资组与版本是同一对象条件中的约束。
func objectOf(r *ent.HcmMemberScope) Object {
	o := Object{Kind: r.ScopeKind, Key: r.ScopeKey, Source: r.SourceVersion}
	if r.GroupKey != nil {
		o.Group = *r.GroupKey
	}
	return o
}

// earlier 取授权截止和已计划撤销中的较早者。
func earlier(t time.Time, other time.Time) time.Time {
	if other.Before(t) {
		return other
	}
	return t
}

// copyScope 业务日独立于即时生效期，不随修订改写。
func (s *revision) copyScope(r *ent.HcmMemberScope, a *ent.HcmAssignment, grantID int64) *ent.HcmMemberScopeCreate {
	from := later(later(s.At, r.ValidFrom), a.ValidFrom)
	// 原授权、成员分配、成员范围任一项先失效，都不能借本次上限修订延长。
	end := earlier(s.Until, cutoff(s.previous.ValidUntil, s.previous.RevokedAt))
	end = earlier(end, cutoff(a.ValidUntil, a.RevokedAt))
	end = earlier(end, cutoff(r.ValidUntil, r.RevokedAt))
	if !end.After(from) {
		return nil
	}
	return s.tx.HcmMemberScope.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).
		SetAssignmentID(r.AssignmentID).SetRoleID(r.RoleID).SetGrantID(grantID).SetScopeKind(r.ScopeKind).
		SetScopeKey(r.ScopeKey).SetNillableGroupKey(r.GroupKey).SetSourceVersion(r.SourceVersion).
		SetReason(s.Reason).SetDateFrom(r.DateFrom).SetDateTo(r.DateTo).SetValidFrom(from).SetValidUntil(end)
}

// later 两个授权窗口取较晚的开始时刻。
func later(t, other time.Time) time.Time {
	if other.After(t) {
		return other
	}
	return t
}

// cutoff 处理已安排撤销的分配或范围。
func cutoff(end time.Time, revoke *time.Time) time.Time {
	if revoke == nil {
		return end
	}
	return earlier(end, *revoke)
}

// intersection 仅允许同一权限目录下、新旧上限均包含的完整对象。
func (s *revision) intersection() (map[Object]bool, error) {
	g := s.previous
	// 旧上限关闭、已过期或更换了权限目录时，成员必须重新选择。
	if !g.MenuEnabled || !cutoff(g.ValidUntil, g.RevokedAt).After(s.At) || g.PermissionID != s.PermissionID || g.MenuID != s.MenuID {
		return nil, nil
	}
	old, err := Decode(g)
	if err != nil {
		return nil, err
	}
	return common(old, s.Objects), nil
}

// common 只匹配完整叶级条件及核准版本。
func common(old, current []Object) map[Object]bool {
	prior := make(map[Object]bool, len(old))
	for _, o := range old {
		prior[o] = true
	}
	// 新选择中只保留旧上限包含的完整条件。
	shared := make(map[Object]bool, len(current))
	for _, o := range current {
		if prior[o] {
			shared[o] = true
		}
	}
	return shared
}

// loadAssignments 一次加载同角色尚未结束的分配，实际交集在内存中处理。
func (s *revision) loadAssignments() (map[int64]*ent.HcmAssignment, error) {
	rows, err := s.tx.HcmAssignment.Query().Where(hcmassignment.TenantID(s.TenantID), hcmassignment.BookID(s.BookID),
		hcmassignment.RoleID(s.RoleID), hcmassignment.ValidUntilGT(s.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(s.At))).All(s.ctx)
	if err != nil {
		return nil, err
	}
	// 内存关联保留原分配标识。
	out := make(map[int64]*ent.HcmAssignment, len(rows))
	for _, a := range rows {
		out[a.ID] = a
	}
	return out, nil
}
