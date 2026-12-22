// 历史范围的来源、撤销和归属必须全部成立才可续接。
package scopelimit

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestScopePriorCeiling 即使历史资料混入一条未在旧上限获准的范围，放宽不能恢复该范围。
func TestScopePriorCeiling(t *testing.T) {
	f := setup(t)
	limited := f.in
	limited.Objects = limited.Objects[:1]
	g := f.apply(limited)
	row := f.scope(g, f.assignment(91), f.in.Objects[1], g.ValidFrom)
	// 旧上限未含西店，多出的个人范围只能撤下。
	next := f.in
	next.At = next.At.Add(time.Hour)
	if f.scopes(f.apply(next).ID).ExistX(f.ctx) {
		t.Fatal("放宽使越出原上限的范围生效")
	}
	f.closed(row, next.At)
}

// TestScopeSourceChanged 原组织版本或工资组已变化时不得仅按门店标识匹配。
func TestScopeSourceChanged(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	f.scope(g, f.assignment(1), f.in.Objects[0], f.in.At)
	f.scope(g, f.assignment(2), f.in.Objects[1], f.in.At)
	// 仅更改配套条件，不更改门店键。
	next := f.in
	next.At = next.At.Add(time.Hour)
	next.Objects[0].Source = "v2"
	next.Objects[1].Group = "乙"
	if f.scopes(f.apply(next).ID).ExistX(f.ctx) {
		t.Fatal("原授权继承了新版本或新工资组")
	}
}

// TestScopePreviousEnd 旧授权已安排撤销时，不能把保留行续至原边界之后。
func TestScopePreviousEnd(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	cut := f.in.At.Add(8 * time.Hour)
	f.db.HcmGrant.UpdateOne(g).SetRevokedAt(cut).ExecX(f.ctx)
	f.scope(g, f.assignment(1), f.in.Objects[0], g.ValidFrom)
	next := f.in
	next.At = next.At.Add(time.Hour)
	row := f.scopes(f.apply(next).ID).OnlyX(f.ctx)
	if !row.ValidFrom.Equal(next.At) || !row.ValidUntil.Equal(cut) {
		t.Fatal("超出旧授权截止或提前开始")
	}
}

// TestScopeExpiredRenewal 已到期的上限不能将残留更长的成员行带到新修订。
func TestScopeExpiredRenewal(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	a := f.assignment(1)
	f.scope(g, a, f.in.Objects[0], g.ValidFrom)
	next := f.in
	next.At = next.At.Add(time.Hour)
	f.db.HcmGrant.UpdateOne(g).SetValidUntil(next.At).ExecX(f.ctx)
	if f.scopes(f.apply(next).ID).ExistX(f.ctx) {
		t.Fatal("已到期条件自动恢复")
	}
}

// TestScopeAssignmentEnd 已撤销的分配不得续接，尚待失效的分配只能保留至失效时刻。
func TestScopeAssignmentEnd(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	a, b := f.assignment(1), f.assignment(2)
	kill := f.in.At.Add(2 * time.Hour)
	f.db.HcmAssignment.UpdateOne(a).SetRevokedAt(f.in.At).ExecX(f.ctx)
	f.db.HcmAssignment.UpdateOne(b).SetRevokedAt(kill).ExecX(f.ctx)
	f.scope(g, a, f.in.Objects[1], g.ValidFrom)
	f.scope(g, b, f.in.Objects[1], g.ValidFrom)
	next := f.in
	next.At = next.At.Add(time.Hour)
	rows := f.scopes(f.apply(next).ID).AllX(f.ctx)
	if len(rows) != 1 || rows[0].AssignmentID != b.ID || !rows[0].ValidUntil.Equal(kill) {
		t.Fatal("忽略了分配的撤销期限")
	}
}

// TestScopeIsolatedAction 同一成员同一角色的另一个事项不随当前修订改变。
func TestScopeIsolatedAction(t *testing.T) {
	f := setup(t)
	viewed := f.apply(f.in)
	approved := f.in
	approved.Action = "approve"
	g := f.apply(approved)
	a := f.assignment(5)
	row := f.scope(g, a, f.in.Objects[0], g.ValidFrom)
	f.scope(viewed, a, f.in.Objects[0], viewed.ValidFrom)
	// 关闭查看范围，审批项的修订、成员范围均不变。
	next := f.in
	next.At = next.At.Add(time.Hour)
	next.Objects = nil
	f.apply(next)
	f.unchanged(row)
}

// unchanged 验证历史行保留。
func (f fixture) unchanged(row *ent.HcmMemberScope) {
	current := f.db.HcmMemberScope.GetX(f.ctx, row.ID)
	if current.Version != row.Version || current.RevokedAt != nil {
		f.t.Fatal("其他事项范围被撤销")
	}
}

// TestScopeCancelledBeforeStart 预约开始前已安排撤销的成员范围不得迁移。
func TestScopeCancelledBeforeStart(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	row := f.scope(g, f.assignment(1), f.in.Objects[1], g.ValidFrom.Add(4*time.Hour))
	f.db.HcmMemberScope.UpdateOne(row).SetRevokedAt(g.ValidFrom.Add(3 * time.Hour)).ExecX(f.ctx)
	// 新授权仍早于预约开始，不得错误地将预约改为即时生效。
	next := f.in
	next.At = next.At.Add(time.Hour)
	if f.scopes(f.apply(next).ID).ExistX(f.ctx) {
		t.Fatal("复活了已安排撤销的预约")
	}
}

// TestScopeExpiredRow 历史撤销不得被延后，也不为旧的宽泛父节点创建新范围。
func TestScopeExpiredRow(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	a, b := f.assignment(1), f.assignment(2)
	expired := f.scope(g, a, f.in.Objects[0], g.ValidFrom)
	parent := f.scope(g, b, f.in.Objects[1], g.ValidFrom)
	// 一条已经撤销，一条包含未逐项核验的下级。
	expired = f.db.HcmMemberScope.UpdateOne(expired).SetRevokedAt(g.ValidFrom).SaveX(f.ctx)
	f.db.HcmMemberScope.UpdateOne(parent).SetIncludeChildren(true).ExecX(f.ctx)
	next := f.in
	next.At = next.At.Add(time.Hour)
	if f.scopes(f.apply(next).ID).ExistX(f.ctx) {
		t.Fatal("扩大到未知下级或已撤销范围")
	}
	old := f.db.HcmMemberScope.GetX(f.ctx, expired.ID)
	if old.Version != expired.Version || !old.RevokedAt.Equal(g.ValidFrom) {
		t.Fatal("历史撤销被延后")
	}
}
