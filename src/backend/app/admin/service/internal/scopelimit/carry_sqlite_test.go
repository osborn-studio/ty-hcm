// 在授权修订间只迁移原来已获准且仍属于上限的完整范围。
package scopelimit

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
)

// assignment 代表两个不同成员的独立角色关系。
func (f fixture) assignment(member int64) *ent.HcmAssignment {
	in := f.in
	return f.db.HcmAssignment.Create().SetTenantID(in.TenantID).SetBookID(in.BookID).
		SetRoleID(in.RoleID).SetMembershipID(member).SetAssignedBy(7).SetValidFrom(in.At).
		SetValidUntil(in.Until).SetReason("核准分配").SaveX(f.ctx)
}

// scope 建立一个叶级范围并保留独立的业务日期。
func (f fixture) scope(g *ent.HcmGrant, a *ent.HcmAssignment, o Object, from time.Time) *ent.HcmMemberScope {
	b := f.db.HcmMemberScope.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(g.RoleID).
		SetAssignmentID(a.ID).SetGrantID(g.ID).SetScopeKind(o.Kind).SetScopeKey(o.Key).
		SetSourceVersion(o.Source).SetReason("成员原始分配").SetDateFrom(g.ValidFrom.AddDate(-1, 0, 0)).
		SetDateTo(g.ValidFrom).SetValidFrom(from).SetValidUntil(g.ValidUntil)
	// 可选工资组以空值存储。
	if o.Group != "" {
		b.SetGroupKey(o.Group)
	}
	return b.SaveX(f.ctx)
}

// TestScopeCarryForward 调整后保留甲的预约，不把乙的已取消范围移回。
func TestScopeCarryForward(t *testing.T) {
	f := setup(t)
	old := f.apply(f.in)
	a, b := f.assignment(100), f.assignment(101)
	starts := f.in.At.Add(4 * time.Hour)
	kept := f.scope(old, a, f.in.Objects[1], starts)
	lost := f.scope(old, b, f.in.Objects[0], old.ValidFrom)
	// 收窄为西店，甲仍须等待生效且使用缩短的截止时刻。
	next := f.in
	next.At = next.At.Add(time.Hour)
	next.Objects = next.Objects[1:]
	next.Until = starts.Add(5 * time.Hour)
	current := f.apply(next)
	f.copied(kept, current)
	f.closed(lost, next.At)
	f.expand(current)
}

// expand 放宽回原上限，不恢复乙的东店和甲原来较长的期限。
func (f fixture) expand(current *ent.HcmGrant) {
	t := f.t
	next := f.in
	next.At = next.At.Add(2 * time.Hour)
	last := f.apply(next)
	if !f.scopes(last.ID).OnlyX(f.ctx).ValidUntil.Equal(current.ValidUntil) {
		t.Fatal("放宽恢复旧授权")
	}
}

// scopes 仅查询指定授权修订。
func (f fixture) scopes(grantID int64) *ent.HcmMemberScopeQuery {
	return f.db.HcmMemberScope.Query().Where(hcmmemberscope.GrantID(grantID))
}

// copied 核对新记录保留预约起点、业务期间及完整对象条件。
func (f fixture) copied(old *ent.HcmMemberScope, g *ent.HcmGrant) {
	r := f.scopes(g.ID).OnlyX(f.ctx)
	if r.AssignmentID != old.AssignmentID || r.GroupKey == nil || *r.GroupKey != "甲" || r.ScopeKey != old.ScopeKey || r.ScopeKind != old.ScopeKind {
		f.t.Fatal("迁移时拼接了其他成员或工资组")
	}
	if !r.ValidFrom.Equal(old.ValidFrom) || !r.ValidUntil.Equal(g.ValidUntil) || r.SourceVersion != old.SourceVersion {
		f.t.Fatal("预约起点、有效期或来源版本错误")
	}
	if !r.DateFrom.Equal(old.DateFrom) || !r.DateTo.Equal(old.DateTo) {
		f.t.Fatal("业务日期被改写")
	}
	f.closed(old, g.ValidFrom)
}

// closed 撤销时推进旧范围版本，原始有效时段仍保存。
func (f fixture) closed(old *ent.HcmMemberScope, at time.Time) {
	r := f.db.HcmMemberScope.GetX(f.ctx, old.ID)
	if r.RevokedAt == nil || !r.RevokedAt.Equal(at) || r.Version != old.Version+1 || !r.ValidUntil.Equal(old.ValidUntil) {
		f.t.Fatal("旧范围未正确撤销")
	}
}
