// 清退测试覆盖当前、预约、空绑定分配，成员范围、平台角色投影和委托双方。
package accountwrite

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// accessFixture 聚合一个账号办理涉及的授权、委托和历史任务。
type accessFixture struct {
	c           *ent.Client           // 隔离内存库
	s           subject               // 目标账号
	other       subject               // 委托另一方
	book        *ent.HcmBook          // 合成账套
	role        *ent.Role             // 平台角色
	profile     *ent.HcmRoleProfile   // 角色生命周期
	grant       *ent.HcmGrant         // 授权定义
	assignments []*ent.HcmAssignment  // 当前、预约和已到期分配
	scopes      []*ent.HcmMemberScope // 各分配对应的成员范围
	memberRole  *ent.MembershipRole   // 平台角色投影
	delegations []*ent.HcmDelegation  // 委托和受托记录
	task        *ent.HcmTask          // 不得改写的历史任务
}

// delegationSpec 描述一条双方已核准的合成委托。
type delegationSpec struct {
	key                         string     // 来源键
	principal, delegate         uint32     // 双方成员
	principalBind, delegateBind int64      // 双方当次关联
	from, until                 time.Time  // 有效区间
	revoked                     *time.Time // 原撤销时刻
}

// newAccessFixture 建立账套、角色、授权定义和另一位委托参与人。
func newAccessFixture(t *testing.T, c *ent.Client, s subject) *accessFixture {
	t.Helper()
	f := &accessFixture{c: c, s: s}
	f.other = newSubject(t, c, s.tenant, user.StatusNormal)
	f.book = c.HcmBook.Create().SetTenantID(int64(s.tenant.ID)).SetCode(rand.Text()).SetName("合成账套").
		SetStatus("ENABLED").SetTimeZone("UTC").SaveX(sysContext(t))
	f.role = c.Role.Create().SetTenantID(s.tenant.ID).SetName("合成角色").SetCode(rand.Text()).SetStatus("ON").SaveX(sysContext(t))
	f.profile = c.HcmRoleProfile.Create().SetID(int64(f.role.ID)).SetTenantID(int64(s.tenant.ID)).
		SetNameKey(rand.Text()).SetKind("CUSTOM").SetState("ENABLED").SaveX(sysContext(t))
	return f
}

// prepare 分别建立授权、委托和历史任务前置数据。
func (f *accessFixture) prepare(t *testing.T) {
	t.Helper()
	f.prepareGrant(t)
	f.prepareAssignments(t)
	f.prepareDelegations(t)
	f.prepareTask(t)
}

// prepareGrant 建立一条不得被账号办理修改的授权定义。
func (f *accessFixture) prepareGrant(t *testing.T) {
	t.Helper()
	f.grant = f.c.HcmGrant.Create().SetTenantID(int64(f.s.tenant.ID)).SetBookID(f.book.ID).SetRoleID(int64(f.role.ID)).
		SetRuleKey(rand.Text()).SetPermissionID(1).SetMenuID(1).SetEffect("ALLOW").SetResourceCode("ACCOUNT").
		SetActionCode("READ").SetFieldPolicy([]byte(`{}`)).SetStateSet([]byte(`[]`)).SetCeiling([]byte(`[]`)).
		SetReason("合成授权").SetValidFrom(at.Add(-day)).SetValidUntil(at.Add(3 * day)).SaveX(sysContext(t))
}

// prepareAssignments 建立当前、预约、空绑定及已到期分配和对应范围。
func (f *accessFixture) prepareAssignments(t *testing.T) {
	t.Helper()
	current := f.assignment(t, at.Add(-day), at.Add(day), nil)
	future := f.assignment(t, at.Add(day), at.Add(2*day), nil)
	expired := f.assignment(t, at.Add(-2*day), at.Add(-day), nil)
	f.assignments = []*ent.HcmAssignment{current, future, expired}
	// 每条分配各有独立成员范围。
	for _, a := range f.assignments {
		f.scopes = append(f.scopes, f.scope(t, a))
	}
	f.memberRole = f.c.MembershipRole.Create().SetTenantID(f.s.tenant.ID).SetMembershipID(f.s.member.ID).
		SetRoleID(f.role.ID).SetStatus(membershiprole.StatusActive).SaveX(sysContext(t))
}

// assignment 写入一条指定有效区间和人员关联的角色分配。
func (f *accessFixture) assignment(t *testing.T, from, until time.Time, binding *int64) *ent.HcmAssignment {
	t.Helper()
	return f.c.HcmAssignment.Create().SetTenantID(int64(f.s.tenant.ID)).SetBookID(f.book.ID).
		SetMembershipID(int64(f.s.member.ID)).SetRoleID(int64(f.role.ID)).SetAssignedBy(int64(f.other.user.ID)).
		SetReason("合成分配").SetValidFrom(from).SetValidUntil(until).SetNillableBindingID(binding).SaveX(sysContext(t))
}

// scope 写入一条与分配和授权定义对应的成员范围。
func (f *accessFixture) scope(t *testing.T, a *ent.HcmAssignment) *ent.HcmMemberScope {
	t.Helper()
	return f.c.HcmMemberScope.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(a.RoleID).
		SetAssignmentID(a.ID).SetGrantID(f.grant.ID).SetScopeKind("BOOK").SetScopeKey("synthetic").SetSourceVersion("1").
		SetReason("合成范围").SetValidFrom(a.ValidFrom).SetValidUntil(a.ValidUntil).SetDateFrom(a.ValidFrom).SetDateTo(a.ValidUntil).SaveX(sysContext(t))
}

// prepareDelegations 让目标成员分别成为委托人和受托人，并保留一条已到期历史。
func (f *accessFixture) prepareDelegations(t *testing.T) {
	t.Helper()
	a := insertBinding(t, f.c, f.s, "person-a")
	b := insertBinding(t, f.c, f.other, "person-b")
	base := delegationSpec{principal: f.s.member.ID, delegate: f.other.member.ID, principalBind: a.ID, delegateBind: b.ID,
		from: at.Add(-day), until: at.Add(day)}
	for _, key := range []string{"principal", "delegate", "expired"} {
		spec := base
		spec.key = key
		if key != "principal" {
			spec.principal, spec.delegate = spec.delegate, spec.principal
			spec.principalBind, spec.delegateBind = spec.delegateBind, spec.principalBind
		}
		if key == "expired" {
			spec.from, spec.until = at.Add(-2*day), at.Add(-day)
		}
		f.delegations = append(f.delegations, f.delegation(t, spec))
	}
}

// delegation 写入一条合成委托事实。
func (f *accessFixture) delegation(t *testing.T, spec delegationSpec) *ent.HcmDelegation {
	t.Helper()
	return f.c.HcmDelegation.Create().SetTenantID(int64(f.s.tenant.ID)).SetBookID(f.book.ID).
		SetPrincipalMemberID(int64(spec.principal)).SetDelegateMemberID(int64(spec.delegate)).
		SetPrincipalBindingID(spec.principalBind).SetDelegateBindingID(spec.delegateBind).SetBusinessCode("ACCOUNT").
		SetNodeCode("MANAGE").SetScopeSpec([]byte(`{}`)).SetSourceKey(spec.key).SetSourceVersion("1").SetApprovedRef("synthetic").
		SetValidFrom(spec.from).SetValidUntil(spec.until).SetNillableRevokedAt(spec.revoked).SaveX(sysContext(t))
}

// prepareTask 建立一条必须原样保留的历史任务。
func (f *accessFixture) prepareTask(t *testing.T) {
	t.Helper()
	f.task = f.c.HcmTask.Create().SetTenantID(int64(f.s.tenant.ID)).SetBookID(f.book.ID).SetRevisionID(1).
		SetStepNo(1).SetNodeCode("APPROVE").SetResolution([]byte(`{}`)).SetState("OPEN").SaveX(sysContext(t))
}

// revokedOK 核验撤销时刻和版本是否符合是否清退的预期。
func revokedOK(revoked *time.Time, version int64, want bool) bool {
	if !want {
		return revoked == nil && version == 1
	}
	return revoked != nil && revoked.Equal(at) && version == 2
}

// checkRevoked 核验当前和预约记录清退，已到期记录不动，角色定义及历史任务不改。
func (f *accessFixture) checkRevoked(t *testing.T) {
	t.Helper()
	ctx := sysContext(t)
	for i, a := range f.assignments {
		row := f.c.HcmAssignment.GetX(ctx, a.ID)
		if !revokedOK(row.RevokedAt, row.Version, i < 2) || !row.ValidFrom.Equal(a.ValidFrom) || !row.ValidUntil.Equal(a.ValidUntil) {
			t.Fatalf("分配 %d 清退错误 %+v", i, row)
		}
	}
	for i, s := range f.scopes {
		row := f.c.HcmMemberScope.GetX(ctx, s.ID)
		if !revokedOK(row.RevokedAt, row.Version, i < 2) {
			t.Fatalf("范围 %d 清退错误 %+v", i, row)
		}
	}
	f.checkRelated(ctx, t)
}

// checkRelated 核验委托双方、平台角色投影、授权定义和历史任务。
func (f *accessFixture) checkRelated(ctx context.Context, t *testing.T) {
	t.Helper()
	for i, d := range f.delegations {
		row := f.c.HcmDelegation.GetX(ctx, d.ID)
		if !revokedOK(row.RevokedAt, row.Version, i < 2) {
			t.Fatalf("委托 %d 清退错误 %+v", i, row)
		}
	}
	mr := f.c.MembershipRole.GetX(ctx, f.memberRole.ID)
	if mr.Status != membershiprole.StatusDisabled || mr.EndAt == nil || !mr.EndAt.Equal(at) {
		t.Fatalf("成员角色投影错误 %+v", mr)
	}
	grant, profile, task := f.c.HcmGrant.GetX(ctx, f.grant.ID), f.c.HcmRoleProfile.GetX(ctx, f.profile.ID), f.c.HcmTask.GetX(ctx, f.task.ID)
	if grant.Version != 1 || grant.RevokedAt != nil || profile.State != "ENABLED" || task.Version != 1 || task.State != "OPEN" {
		t.Fatalf("定义或历史任务被修改 grant=%+v profile=%+v task=%+v", grant, profile, task)
	}
}

// TestAccountDisableRevokesAccess 停用同步清退当前、预约和委托双方的权限。
func TestAccountDisableRevokesAccess(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	f := newAccessFixture(t, c, s)
	f.prepare(t)
	_, err := apply(t, c, actionInput(s, "DISABLE"), true)
	expect(t, err, nil)
	f.checkRevoked(t)
	checkState(t, c, s.user.ID, user.StatusDisabled, 2, at)
}

// TestAccountBindingActionsRevokeAccess 所有人员关联变更均执行同一套清退。
func TestAccountBindingActionsRevokeAccess(t *testing.T) {
	for _, action := range []string{"BIND", "UNBIND", "REBIND"} {
		t.Run(action, func(t *testing.T) {
			c := newClient(t)
			s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
			f := newAccessFixture(t, c, s)
			f.prepare(t)
			in := bindingInput(s, action, "person-c")
			if action == "UNBIND" {
				in = actionInput(s, action)
			}
			if action == "BIND" {
				f.c.HcmPersonBinding.Update().SetEndedAt(at.Add(-day)).ExecX(sysContext(t))
			}
			_, err := apply(t, c, in, true)
			expect(t, err, nil)
			f.checkRevoked(t)
		})
	}
}

// TestAccountEnableDoesNotRestoreAccess 重新启用只改变账号状态和版本，不恢复任何旧权。
func TestAccountEnableDoesNotRestoreAccess(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	f := newAccessFixture(t, c, s)
	f.prepare(t)
	_, err := apply(t, c, actionInput(s, "DISABLE"), true)
	expect(t, err, nil)
	in := actionInput(s, "ENABLE")
	in.ExpectedVersion, in.At = 2, at.Add(day)
	_, err = apply(t, c, in, true)
	expect(t, err, nil)
	f.checkRevoked(t)
	checkState(t, c, s.user.ID, user.StatusNormal, 3, at.Add(day))
}

// preparePriorRevoked 建立已经撤销但原有效期尚未结束的授权和委托。
func (f *accessFixture) preparePriorRevoked(t *testing.T, prior time.Time) {
	t.Helper()
	f.prepareGrant(t)
	a := f.assignment(t, at.Add(-day), at.Add(day), nil)
	f.c.HcmAssignment.UpdateOneID(a.ID).SetRevokedAt(prior).ExecX(sysContext(t))
	s := f.scope(t, a)
	f.c.HcmMemberScope.UpdateOneID(s.ID).SetRevokedAt(prior).ExecX(sysContext(t))
	f.assignments, f.scopes = []*ent.HcmAssignment{a}, []*ent.HcmMemberScope{s}
	bindingA, bindingB := insertBinding(t, f.c, f.s, "person-a"), insertBinding(t, f.c, f.other, "person-b")
	spec := delegationSpec{key: "prior", principal: f.s.member.ID, delegate: f.other.member.ID,
		principalBind: bindingA.ID, delegateBind: bindingB.ID, from: at.Add(-day), until: at.Add(day), revoked: &prior}
	f.delegations = []*ent.HcmDelegation{f.delegation(t, spec)}
	f.memberRole = f.c.MembershipRole.Create().SetTenantID(f.s.tenant.ID).SetMembershipID(f.s.member.ID).
		SetRoleID(f.role.ID).SetStatus(membershiprole.StatusDisabled).SetEndAt(prior).SaveX(sysContext(t))
}

// TestAccountRevokeDoesNotDelay 已有撤销时刻和结束时刻均不得被延后。
func TestAccountRevokeDoesNotDelay(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	f := newAccessFixture(t, c, s)
	prior := at.Add(-time.Hour)
	f.preparePriorRevoked(t, prior)
	_, err := apply(t, c, actionInput(s, "DISABLE"), true)
	expect(t, err, nil)
	f.checkPriorRevoked(t, prior)
	checkState(t, c, s.user.ID, user.StatusDisabled, 2, at)
}

// checkPriorRevoked 逐类核验既有撤销时刻和版本保持不变。
func (f *accessFixture) checkPriorRevoked(t *testing.T, prior time.Time) {
	t.Helper()
	ctx := sysContext(t)
	a := f.c.HcmAssignment.GetX(ctx, f.assignments[0].ID)
	s := f.c.HcmMemberScope.GetX(ctx, f.scopes[0].ID)
	d := f.c.HcmDelegation.GetX(ctx, f.delegations[0].ID)
	mr := f.c.MembershipRole.GetX(ctx, f.memberRole.ID)
	if !notDelayed(a.RevokedAt, a.Version, prior) || !notDelayed(s.RevokedAt, s.Version, prior) ||
		!notDelayed(d.RevokedAt, d.Version, prior) || mr.EndAt == nil || !mr.EndAt.Equal(prior) {
		t.Fatalf("既有撤销被延后 assignment=%+v scope=%+v delegation=%+v role=%+v", a, s, d, mr)
	}
}

// notDelayed 判断既有撤销记录没有被本次办理推进。
func notDelayed(revoked *time.Time, version int64, prior time.Time) bool {
	return revoked != nil && revoked.Equal(prior) && version == 1
}
