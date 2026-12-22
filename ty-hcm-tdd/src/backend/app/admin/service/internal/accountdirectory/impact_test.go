// 当前人员绑定与停用换绑影响数的验收。
package accountdirectory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// bindingInput 描述一次合成人员关联。
type bindingInput struct {
	account account    // 关联账号
	person  string     // 自然人键
	bound   time.Time  // 关联时刻
	ended   *time.Time // 结束时刻
}

// assignmentInput 描述一次合成角色分配。
type assignmentInput struct {
	account account      // 目标账号
	book    *ent.HcmBook // 所属账套
	role    *ent.Role    // 平台角色
	from    time.Time    // 起始时刻
	until   time.Time    // 截止时刻
	revoked *time.Time   // 撤销时刻
}

// delegationInput 描述一次双方已绑定的合成委托。
type delegationInput struct {
	key       string       // 来源标识
	book      *ent.HcmBook // 所属账套
	principal account      // 委托账号
	delegate  account      // 受托账号
	from      time.Time    // 起始时刻
	until     time.Time    // 截止时刻
	revoked   *time.Time   // 撤销时刻
}

// impactData 聚合影响验收所需的双方及绑定。
type impactData struct {
	a, b      account               // 委托双方账号
	role      *ent.Role             // 分配角色
	principal *ent.HcmPersonBinding // 委托方当前绑定
	delegate  *ent.HcmPersonBinding // 受托方当前绑定
}

// addBinding 写入合成人员关联历史。
func (f *fixture) addBinding(t *testing.T, in bindingInput) *ent.HcmPersonBinding {
	t.Helper()
	return f.db.HcmPersonBinding.Create().SetUserID(int64(in.account.user.ID)).SetPersonKey(in.person).
		SetBoundAt(in.bound).SetNillableEndedAt(in.ended).SetEvidenceRef("synthetic").SaveX(f.ctx)
}

// addAssignment 写入合成角色分配。
func (f *fixture) addAssignment(t *testing.T, in assignmentInput) {
	t.Helper()
	f.db.HcmAssignment.Create().SetTenantID(int64(f.tenant.ID)).SetBookID(in.book.ID).SetMembershipID(int64(in.account.member.ID)).
		SetRoleID(int64(in.role.ID)).SetAssignedBy(1).SetReason("合成影响").SetValidFrom(in.from).
		SetValidUntil(in.until).SetNillableRevokedAt(in.revoked).SaveX(f.ctx)
}

// addDelegation 写入当前双方绑定对应的合成委托。
func (f *fixture) addDelegation(t *testing.T, in delegationInput, principalBinding, delegateBinding *ent.HcmPersonBinding) {
	t.Helper()
	f.db.HcmDelegation.Create().SetTenantID(int64(f.tenant.ID)).SetBookID(in.book.ID).
		SetPrincipalMemberID(int64(in.principal.member.ID)).SetDelegateMemberID(int64(in.delegate.member.ID)).
		SetPrincipalBindingID(principalBinding.ID).SetDelegateBindingID(delegateBinding.ID).SetBusinessCode("ACCOUNT").
		SetNodeCode("MANAGE").SetScopeSpec([]byte(`{}`)).SetSourceKey(in.key).SetSourceVersion("1").SetApprovedRef("synthetic").
		SetValidFrom(in.from).SetValidUntil(in.until).SetNillableRevokedAt(in.revoked).SaveX(f.ctx)
}

// TestCurrentBinding 只展示快照时刻已经开始且尚未结束的关联。
func TestCurrentBinding(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "bound", epoch: true})
	ended, bound := f.at.Add(-time.Hour), f.at.Add(-time.Minute)
	f.addBinding(t, bindingInput{account: a, person: "old-person", bound: f.at.Add(-2 * time.Hour), ended: &ended})
	current := f.addBinding(t, bindingInput{account: a, person: "person-a", bound: bound})
	row, err := One(f.ctx, f.db, f.scope(), a.user.ID)
	expectError(t, err, nil)
	if row.BindingID != current.ID || row.PersonKey != "person-a" || row.BoundAt == nil || !row.BoundAt.Equal(bound) {
		t.Fatalf("当前绑定错误：%+v", row)
	}
	future := f.addAccount(t, accountSpec{username: "future-binding", epoch: true})
	f.addBinding(t, bindingInput{account: future, person: "future-person", bound: f.at.Add(time.Hour)})
	row, err = One(f.ctx, f.db, f.scope(), future.user.ID)
	expectError(t, err, nil)
	if row.BindingID != 0 || row.PersonKey != "" || row.BoundAt != nil {
		t.Fatalf("预约绑定被当作当前绑定：%+v", row)
	}
}

// TestImpactCounts 当前及预约分配、委托双方均计入影响预览。
func TestImpactCounts(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "impact-a", epoch: true})
	b := f.addAccount(t, accountSpec{username: "impact-b", epoch: true})
	r := f.addRole(t, "Impact", "ON", "ENABLED")
	ab := f.addBinding(t, bindingInput{account: a, person: "person-a", bound: f.at.Add(-time.Hour)})
	bb := f.addBinding(t, bindingInput{account: b, person: "person-b", bound: f.at.Add(-time.Hour)})
	addImpactWindows(t, f, impactData{a: a, b: b, role: r, principal: ab, delegate: bb})
	first, err := One(f.ctx, f.db, f.scope(), a.user.ID)
	expectError(t, err, nil)
	second, err := One(f.ctx, f.db, f.scope(), b.user.ID)
	expectError(t, err, nil)
	if first.Assignments != 2 || first.Delegations != 2 || second.Assignments != 0 || second.Delegations != 2 {
		t.Fatalf("影响数错误：first=%+v，second=%+v", first, second)
	}
}

// addImpactWindows 填充有效、预约、过期及已撤销的影响数据。
func addImpactWindows(t *testing.T, f *fixture, data impactData) {
	t.Helper()
	a, b, r, ab, bb := data.a, data.b, data.role, data.principal, data.delegate
	from, until := f.at.Add(-time.Hour), f.at.Add(24*time.Hour)
	revoked := f.at.Add(-time.Minute)
	f.addAssignment(t, assignmentInput{account: a, book: f.book, role: r, from: from, until: until})
	f.addAssignment(t, assignmentInput{account: a, book: f.book, role: r, from: f.at.Add(time.Hour), until: until})
	f.addAssignment(t, assignmentInput{account: a, book: f.book, role: r, from: from, until: f.at.Add(-time.Minute)})
	f.addAssignment(t, assignmentInput{account: a, book: f.book, role: r, from: from, until: until, revoked: &revoked})
	f.addDelegation(t, delegationInput{key: "current", book: f.book, principal: a, delegate: b, from: from, until: until}, ab, bb)
	f.addDelegation(t, delegationInput{key: "future", book: f.book, principal: b, delegate: a, from: f.at.Add(time.Hour), until: until}, bb, ab)
	f.addDelegation(t, delegationInput{key: "revoked", book: f.book, principal: a, delegate: b, from: from, until: until, revoked: &revoked}, ab, bb)
}
