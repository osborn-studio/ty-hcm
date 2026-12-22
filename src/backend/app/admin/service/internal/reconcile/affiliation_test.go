// 存量目录的结构性冲突不能因迁移前后行摘要一致而被忽略。
package reconcile

import (
	"crypto/rand"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/roles"
)

// directorySample 复用演练的部门和岗位，样本没有未决指令，单独验证切换条件。
func directorySample(t *testing.T) *fixture {
	t.Helper()
	db, ctx := testDB(t)
	a, err := db.Account(ctx, "linkcheck", rand.Text())
	check(t, err)
	f := &fixture{db: db, ctx: ctx, actor: roles.Actor{TenantID: a.TenantID, MembershipID: a.MembershipID}}
	// 与还原演练同样生成一条成员组织、一条成员岗位。
	tx, err := db.Client.Tx(ctx)
	check(t, err)
	defer cleanup.Finish(tx.Rollback)
	f.affiliation(tx)
	check(t, tx.Commit())
	f.assertDirectory(t)
	return f
}

// assertDirectory 对同一个快照做自比较，只有基线自身冲突才能阻止还原和切换。
func (f *fixture) assertDirectory(t *testing.T, want ...Key) {
	t.Helper()
	snapshot := f.capture(t)
	report := Compare(snapshot, snapshot)
	allow := len(want) == 0
	// 核对冲突的物理表和原主键，不能靠另一项未决事项误打误撞地阻断。
	if len(report.Pending) != 0 || !slices.Equal(report.Conflicts, want) || report.CanRestore() != allow || report.CanSwitch() != allow {
		t.Fatalf("预期目录冲突 %v，实际 %v", want, report)
	}
}

// TestPositionOrgConflict 成员仍属原部门，岗位已经移到同一企业另一部门。
func TestPositionOrgConflict(t *testing.T) {
	f := directorySample(t)
	db := f.db.Client
	id := db.MembershipPosition.Query().OnlyIDX(f.ctx)
	other := db.OrgUnit.Create().SetTenantID(f.actor.TenantID).SetCode("branch").SetName("另一部门").SetStatus("ON").SaveX(f.ctx)
	// 岗位所属部门必须出现在该成员的有效组织集合。
	db.Position.Update().SetOrgUnitID(other.ID).ExecX(f.ctx)
	f.assertDirectory(t, Key{"sys_membership_positions", int64(id)})
	// 多组织成员持有相同岗位应当通过，不强制唯一部门。
	db.MembershipOrgUnit.Create().SetTenantID(f.actor.TenantID).SetMembershipID(f.actor.MembershipID).
		SetOrgUnitID(other.ID).SetStatus("ACTIVE").ExecX(f.ctx)
	f.assertDirectory(t)
}

// TestCrossTenantAffiliation 部门上级、岗位归属和成员组织均必须属于本企业。
func TestCrossTenantAffiliation(t *testing.T) {
	f := directorySample(t)
	db, tid := f.db.Client, f.actor.TenantID
	other := db.Tenant.Create().SetCode("second").SetName("独立企业").SetStatus("ON").SaveX(f.ctx)
	org := db.OrgUnit.Create().SetTenantID(other.ID).SetCode("external").SetName("外部组织").SetStatus("ON").SaveX(f.ctx)
	f.assertDirectory(t)
	// 这三条引用的目标真实存在，但属于另一个企业。岗位尚无人任职也不能放行。
	child := db.OrgUnit.Create().SetTenantID(tid).SetCode("leaf").SetName("子部门").SetParentID(org.ID).SetStatus("ON").SaveX(f.ctx)
	job := db.Position.Create().SetTenantID(tid).SetCode("spare").SetName("未分配岗").SetOrgUnitID(org.ID).SetStatus("ON").SaveX(f.ctx)
	link := db.MembershipOrgUnit.Create().SetTenantID(tid).SetMembershipID(f.actor.MembershipID).
		SetOrgUnitID(org.ID).SetStatus("ACTIVE").SaveX(f.ctx)
	f.assertDirectory(t, Key{"sys_membership_org_units", int64(link.ID)}, Key{"sys_org_units", int64(child.ID)}, Key{"sys_positions", int64(job.ID)})
}

// TestCrossTenantMember 同一外部成员同时被本企业的组织、岗位引用，关联彼此匹配仍须拒绝。
func TestCrossTenantMember(t *testing.T) {
	f := directorySample(t)
	db, tid := f.db.Client, f.actor.TenantID
	other := db.Tenant.Create().SetCode("another").SetName("演练乙方").SetStatus("ON").SaveX(f.ctx)
	usr := db.User.Create().SetTenantID(other.ID).SetUsername("other").SetStatus("NORMAL").SaveX(f.ctx)
	member := db.Membership.Create().SetTenantID(other.ID).SetUserID(usr.ID).SetStatus("ACTIVE").SaveX(f.ctx)
	role := db.Role.Create().SetTenantID(other.ID).SetCode("other").SetName("外部角色").SetStatus("ON").SaveX(f.ctx)
	f.assertDirectory(t)
	// 故意让两类本地关联都指向同一名其他租户的成员，并给本地成员分配外部角色。
	org, job := db.MembershipOrgUnit.Query().OnlyIDX(f.ctx), db.MembershipPosition.Query().OnlyIDX(f.ctx)
	db.MembershipOrgUnit.UpdateOneID(org).SetMembershipID(member.ID).ExecX(f.ctx)
	db.MembershipPosition.UpdateOneID(job).SetMembershipID(member.ID).ExecX(f.ctx)
	link := db.MembershipRole.Create().SetTenantID(tid).SetMembershipID(f.actor.MembershipID).SetRoleID(role.ID).SetStatus("ACTIVE").SaveX(f.ctx)
	f.assertDirectory(t, Key{"sys_membership_org_units", int64(org)}, Key{"sys_membership_positions", int64(job)}, Key{"sys_membership_roles", int64(link.ID)})
}

// TestCrossTenantAccount 即使组织和岗位都指向本企业成员，也不能把整组关系绑定到其他企业的账号。
func TestCrossTenantAccount(t *testing.T) {
	f := directorySample(t)
	db := f.db.Client
	other := db.Tenant.Create().SetCode("neighbor").SetName("另一企业").SetStatus("ON").SaveX(f.ctx)
	usr := db.User.Create().SetTenantID(other.ID).SetUsername("foreign").SetStatus("NORMAL").SaveX(f.ctx)
	f.assertDirectory(t)
	// 账号和企业成员都真实存在，只有租户不一致。
	db.Membership.UpdateOneID(f.actor.MembershipID).SetUserID(usr.ID).ExecX(f.ctx)
	f.assertDirectory(t, Key{"sys_memberships", int64(f.actor.MembershipID)})
}

// TestInactiveAffiliation 组织停用不能继续承接启用岗位或有效成员，已结束的关联不再要求当下覆盖。
func TestInactiveAffiliation(t *testing.T) {
	f := directorySample(t)
	db, past := f.db.Client, time.Now().UTC().Add(-hour)
	org, job := db.MembershipOrgUnit.Query().OnlyIDX(f.ctx), db.Position.Query().OnlyIDX(f.ctx)
	link := db.MembershipPosition.Query().OnlyIDX(f.ctx)
	// 只有岗位关联仍有效，所属组织关联已结束。
	db.MembershipOrgUnit.UpdateOneID(org).SetEndAt(past).ExecX(f.ctx)
	f.assertDirectory(t, Key{"sys_membership_positions", int64(link)})
	db.MembershipPosition.UpdateOneID(link).SetEndAt(past).ExecX(f.ctx)
	f.assertDirectory(t)
	// 恢复当前组织关联，组织停用后仍有在用的成员关系和启用岗位。
	db.MembershipOrgUnit.UpdateOneID(org).ClearEndAt().ExecX(f.ctx)
	db.OrgUnit.Update().SetStatus("OFF").ExecX(f.ctx)
	f.assertDirectory(t, Key{"sys_membership_org_units", int64(org)}, Key{"sys_positions", int64(job)})
}

// TestLegacyMemberConflict 原平台单归属字段仍然受组织和岗位停用校验保护，也要对照其所属组织。
func TestLegacyMemberConflict(t *testing.T) {
	f := directorySample(t)
	db, id := f.db.Client, f.actor.MembershipID
	org, job := db.OrgUnit.Query().OnlyIDX(f.ctx), db.Position.Query().OnlyIDX(f.ctx)
	db.Membership.UpdateOneID(id).SetOrgUnitID(org).SetPositionID(job).ExecX(f.ctx)
	f.assertDirectory(t)
	// 新关联表依旧正确，不能掩盖原字段中的归属错配。
	extra := db.OrgUnit.Create().SetTenantID(f.actor.TenantID).SetCode("extra").SetName("另一组织").SetStatus("ON").SaveX(f.ctx)
	db.Membership.UpdateOneID(id).SetOrgUnitID(extra.ID).ExecX(f.ctx)
	f.assertDirectory(t, Key{"sys_memberships", int64(id)})
	// 原字段只剩一项时也需要复核租户。
	other := db.Tenant.Create().SetCode("elsewhere").SetName("另一客户").SetStatus("ON").SaveX(f.ctx)
	external := db.OrgUnit.Create().SetTenantID(other.ID).SetCode("remote").SetName("另一个组织").SetStatus("ON").SaveX(f.ctx)
	db.Membership.UpdateOneID(id).SetOrgUnitID(external.ID).ClearPositionID().ExecX(f.ctx)
	f.assertDirectory(t, Key{"sys_memberships", int64(id)})
}
