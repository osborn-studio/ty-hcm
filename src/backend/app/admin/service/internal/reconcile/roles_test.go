// 企业既有自定义角色的 PostgreSQL 迁移、凭据重登、物理恢复及差异阻断演练。
package reconcile

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/roles"
)

// roleEvidence 用稳定编号复核业务关系，快照仍覆盖所有表的完整行。
type roleEvidence struct {
	allow    *ent.HcmGrant      // 角色原有授权
	deny     *ent.HcmGrant      // 经角色分配约束成员的显式拒绝
	task     *ent.HcmTask       // 角色节点实际待办
	delegate *ent.HcmDelegation // 受托人的批准依据
}

// TestRoleMigration 已有角色升版及还原后必须能重登并追溯同一批角色、分配、委托及待办。
func TestRoleMigration(t *testing.T) {
	f := sample(t)
	ev := f.roleGrants()
	ev.task, ev.delegate = f.roleTasks(t)
	f.legacy(t)
	b := f.backup(t)
	f.upgrade(t)
	f.checkRoles(t, b, ev)
	// 只在无业务增量时恢复本测试模式，然后再次应用正式迁移。
	check(t, f.restore(t, b))
	f.indexState(t, false)
	f.checkRoles(t, b, ev)
	f.upgrade(t)
	f.checkRoles(t, b, ev)
}

// roleGrants 保留可辨别的字段用途。当前模型的拒绝依据为成员所分配角色上的 DENY。
func (f *fixture) roleGrants() roleEvidence {
	db := f.db.Client
	original := db.HcmGrant.Query().Where(hcmgrant.RoleID(int64(f.response.ID)), hcmgrant.Effect("ALLOW")).OnlyX(f.ctx)
	g := db.HcmGrant.UpdateOne(original).SetFieldPolicy([]byte(`{"salary":"masked"}`)).SaveX(f.ctx)
	// 与原授权共享业务动作、权限项、菜单和有效期，拒绝本身不创建额外成员授权。
	d := db.HcmGrant.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(g.RoleID).SetRuleKey("deny-verify").
		SetResourceCode(g.ResourceCode).SetActionCode(g.ActionCode).SetPermissionID(g.PermissionID).SetMenuID(g.MenuID).
		SetStateSet(g.StateSet).SetEffect("DENY").SetMenuEnabled(false).SetFieldPolicy(g.FieldPolicy).SetCeiling(g.Ceiling).
		SetValidFrom(g.ValidFrom).SetValidUntil(g.ValidUntil).SetReason("保留原有拒绝").SaveX(f.ctx)
	return roleEvidence{allow: g, deny: d}
}

// roleTasks 受托人与申请人各有独立账号、成员、绑定，角色及委托均按稳定编号关联。
func (f *fixture) roleTasks(t *testing.T) (*ent.HcmTask, *ent.HcmDelegation) {
	t.Helper()
	tx, err := f.db.Client.Tx(f.ctx)
	check(t, err)
	defer cleanup.Finish(tx.Rollback)
	revision := f.roleRevision(tx)
	member, binding := f.roleMember(tx)
	// 委托事实与未决待办同时保存，避免产生没有原单的指派。
	d := tx.HcmDelegation.Create().SetTenantID(revision.TenantID).SetBookID(revision.BookID).SetBusinessCode("review").SetNodeCode("verify").
		SetPrincipalMemberID(int64(f.actor.MembershipID)).SetPrincipalBindingID(f.binding).SetDelegateMemberID(member).SetDelegateBindingID(binding).
		SetValidFrom(f.at.Add(-hour)).SetValidUntil(f.at.Add(32 * hour)).SetScopeSpec([]byte(`{"store":"store-a"}`)).
		SetSourceKey("legacy").SetSourceVersion("v1").SetApprovedRef("legacy-approval").SaveX(f.ctx)
	task := tx.HcmTask.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(revision.ID).SetStepNo(1).SetNodeCode(d.NodeCode).
		SetDelegationID(d.ID).SetPrincipalMemberID(d.PrincipalMemberID).SetAssigneeMemberID(member).SetAssigneeBindingID(binding).
		SetState("OPEN").SetRoleID(int64(f.response.ID)).SetResolution([]byte(`{"source":"legacy"}`)).SaveX(f.ctx)
	check(t, tx.Commit())
	return task, d
}

// roleMember 仅在隔离模式建立新的合成成员和独立的有效身份绑定。
func (f *fixture) roleMember(tx *ent.Tx) (int64, int64) {
	tid := f.actor.TenantID
	u := tx.User.Create().SetTenantID(tid).SetUsername(rand.Text()).SetStatus("NORMAL").SaveX(f.ctx)
	// 人员绑定须引用同一账号已登记的身份代次。
	tx.HcmAccountEpoch.Create().SetID(int64(u.ID)).ExecX(f.ctx)
	m := tx.Membership.Create().SetTenantID(tid).SetUserID(u.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(f.ctx)
	binding := tx.HcmPersonBinding.Create().SetUserID(int64(u.ID)).SetPersonKey(rand.Text()).
		SetBoundAt(f.at.Add(-24 * hour)).SetEvidenceRef("legacy-link").SaveX(f.ctx)
	return int64(m.ID), binding.ID
}

// roleRevision 保留未决审批的原单、发布版本、角色节点及提交人快照。
func (f *fixture) roleRevision(tx *ent.Tx) *ent.HcmRevision {
	a := f.actor
	owner, binding := f.roleMember(tx)
	nodes := []byte(fmt.Sprintf(`[{"roleId":"%d","nodeCode":"verify"}]`, f.response.ID))
	rule := tx.HcmFlowRule.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetBusinessCode("review").
		SetCompanyKey("company").SetRuleKey("role-review").SetFormKey("role-review").SetPublishedBy(int64(a.UserID)).
		SetValidFrom(f.at.Add(-hour)).SetValidUntil(f.at.Add(48 * hour)).SetPublishedAt(f.at.Add(-hour)).
		SetScopeSpec([]byte("{}")).SetNodes(nodes).SaveX(f.ctx)
	// 原单与有效修订在同一事务完成。
	c := tx.HcmCase.Create().SetTenantID(rule.TenantID).SetBookID(rule.BookID).SetCompanyKey(rule.CompanyKey).
		SetBusinessCode(rule.BusinessCode).SetObjectKey("role-case").SaveX(f.ctx)
	return tx.HcmRevision.Create().SetTenantID(c.TenantID).SetBookID(c.BookID).SetCaseID(c.ID).SetRevisionNo(1).
		SetOwnerMemberID(owner).SetOwnerBindingID(binding).SetFormKey(rule.FormKey).SetFormVersion("v1").
		SetPayload([]byte("{}")).SetFlowRuleID(rule.ID).SetSnapshot(nodes).SetSubmitterBindingID(binding).
		SetSubmittedAt(f.at).SetAcceptNo(rand.Text()).SetApprovalState("PENDING").SetCurrentStep(1).SaveX(f.ctx)
}

// checkRoles 每个阶段都重新登录并验证原受理回执、当前角色及全部冻结事实。
func (f *fixture) checkRoles(t *testing.T, b archive, ev roleEvidence) {
	t.Helper()
	actor, store := f.login(t), roles.New(f.db.Client)
	replay, err := store.Change(f.ctx, actor, f.accepted)
	check(t, err)
	rows, count, err := store.List(f.ctx, actor, roles.Filter{Query: f.response.Code})
	check(t, err)
	// 首次回执保留草稿，当前版本应为已启用的同一角色。
	if replay != f.response || actor != f.actor || count != 1 || rows[0].State != "ENABLED" || rows[0].Kind != "CUSTOM" ||
		rows[0].Version != f.response.Version+1 || rows[0].ID != replay.ID || rows[0].Code != replay.Code || rows[0].Name != replay.Name {
		t.Fatal("原角色的受理、名称、稳定编号或生命周期发生变化")
	}
	f.checkRoleGrants(t, ev)
	f.checkRoleSchedule(t, ev)
	f.checkRoleTask(t, ev)
	f.checkRoleSnapshot(t, b, ev)
}

// checkRoleGrants 原始业务动作、菜单、字段用途和拒绝不可丢失。
func (f *fixture) checkRoleGrants(t *testing.T, ev roleEvidence) {
	t.Helper()
	db := f.db.Client
	g, d := db.HcmGrant.GetX(f.ctx, ev.allow.ID), db.HcmGrant.GetX(f.ctx, ev.deny.ID)
	fields := map[string]string{}
	check(t, json.Unmarshal(g.FieldPolicy, &fields))
	if fields["salary"] != "masked" || g.ActionCode != "verify" || g.ResourceCode != "record" || g.RoleID != int64(f.response.ID) ||
		g.PermissionID != ev.allow.PermissionID || g.MenuID != ev.allow.MenuID || !g.MenuEnabled || g.Effect != "ALLOW" {
		t.Fatal("原角色权限、动作或字段策略变化")
	}
	// 同一角色和事项的拒绝必须仍指向原授权目录。
	if d.Effect != "DENY" || d.MenuEnabled || d.RoleID != g.RoleID || d.ActionCode != g.ActionCode || d.PermissionID != g.PermissionID ||
		d.MenuID != g.MenuID || !d.ValidFrom.Equal(g.ValidFrom) || !d.ValidUntil.Equal(g.ValidUntil) {
		t.Fatal("角色上的显式拒绝被遗漏、放宽或改期")
	}
}

// checkRoleSchedule 同时核对成员关联、个人范围、原审批期限和预定撤销。
func (f *fixture) checkRoleSchedule(t *testing.T, ev roleEvidence) {
	t.Helper()
	db := f.db.Client
	scope := db.HcmMemberScope.GetX(f.ctx, f.future)
	a := db.HcmAssignment.GetX(f.ctx, scope.AssignmentID)
	if scope.GrantID != ev.allow.ID || scope.RoleID != a.RoleID || scope.ScopeKey != "store-a" || scope.ScopeKind != "STORE" ||
		a.RoleID != int64(f.response.ID) || a.MembershipID != int64(f.actor.MembershipID) || a.BindingID == nil || *a.BindingID != f.binding {
		t.Fatal("预约分配和成员范围的关联变更")
	}
	// 原有效期不能被延长，原先预约的撤销也不能提前或遗漏。
	if !a.ValidFrom.Equal(f.at.Add(24*hour)) || !a.ValidUntil.Equal(f.at.Add(48*hour)) || !scope.ValidFrom.Equal(a.ValidFrom) ||
		!scope.ValidUntil.Equal(a.ValidUntil) || scope.RevokedAt == nil || a.RevokedAt == nil ||
		!a.RevokedAt.Equal(f.at.Add(32*hour)) || !scope.RevokedAt.Equal(*a.RevokedAt) {
		t.Fatal("成员期限或预约撤销变化")
	}
}

// checkRoleTask 委托、实际待办、应办成员和身份绑定应同时保留。
func (f *fixture) checkRoleTask(t *testing.T, ev roleEvidence) {
	t.Helper()
	db := f.db.Client
	d, task := db.HcmDelegation.GetX(f.ctx, ev.delegate.ID), db.HcmTask.GetX(f.ctx, ev.task.ID)
	if d.PrincipalBindingID != f.binding || d.PrincipalMemberID != int64(f.actor.MembershipID) || d.DelegateMemberID != ev.delegate.DelegateMemberID ||
		d.DelegateBindingID != ev.delegate.DelegateBindingID || d.ApprovedRef != ev.delegate.ApprovedRef || !d.ValidUntil.Equal(ev.delegate.ValidUntil) {
		t.Fatal("委托身份或核准依据变化")
	}
	// 使用同一个稳定节点、角色及委托依据，不能转交给其他账号。
	if task.State != "OPEN" || task.RoleID == nil || *task.RoleID != int64(f.response.ID) || task.NodeCode != d.NodeCode ||
		task.PrincipalMemberID == nil || *task.PrincipalMemberID != d.PrincipalMemberID || task.DelegationID == nil || *task.DelegationID != d.ID ||
		task.AssigneeMemberID == nil || *task.AssigneeMemberID != d.DelegateMemberID || task.AssigneeBindingID == nil || *task.AssigneeBindingID != d.DelegateBindingID {
		t.Fatal("原审批待办、角色或实办身份变化")
	}
}

// checkRoleSnapshot 保留原始两项未决执行，以及本次补充的审批修订和未完任务。
func (f *fixture) checkRoleSnapshot(t *testing.T, b archive, ev roleEvidence) {
	t.Helper()
	report := Compare(b.before, f.capture(t))
	if !report.CanRestore() || report.CanSwitch() || len(report.Pending) != 4 ||
		!slices.Contains(report.Pending, Key{hcmtask.Table, ev.task.ID}) || !slices.Contains(report.Pending, Key{hcmrevision.Table, ev.task.RevisionID}) {
		t.Fatal("待办未保全或错误允许切换", report)
	}
	t.Logf("全量核对 %d 行无差异，原自定义角色及委托、拒绝和预约撤销保留，未决 %v 阻止切换", len(b.before.rows), report.Pending)
}

// TestRoleMigrationDrift 对照没有待办的合成基线，逐项验证扩权、新增、遗漏和投影冲突均能独立阻断切换。
func TestRoleMigrationDrift(t *testing.T) {
	f := sample(t)
	ev := f.roleGrants()
	f.completedSample()
	b := f.backup(t)
	if !Compare(b.before, f.capture(t)).CanSwitch() {
		t.Fatal("已结清合成基线应满足对账条件")
	}
	// 使用真实写入制造扩权和增量，再删去原拒绝作为丢失样本。
	f.roleDrift(t, b, ev)
	if err := f.restore(t, b); !errors.Is(err, errDrift) {
		t.Fatal("有变化时错误允许覆盖", err)
	}
	after := Compare(b.before, f.capture(t))
	if after.CanSwitch() || after.CanRestore() || len(after.Changed) != 2 || len(after.Missing) != 1 || len(after.Added) != 1 || len(after.Conflicts) != 1 {
		t.Fatal("拒绝回退后增量被覆盖", after)
	}
	t.Logf("已阻止切换和覆盖，新增 %v，遗漏 %v，扩权及关系变化 %v，冲突 %v", after.Added, after.Missing, after.Changed, after.Conflicts)
}

// completedSample 在第二个隔离样本中模拟已有终止依据的原指令，无外部调用。
func (f *fixture) completedSample() {
	db := f.db.Client
	exec := db.HcmExecution.Query().OnlyX(f.ctx)
	db.HcmExecution.UpdateOne(exec).SetState("TERMINATED").SetEvidenceRef("synthetic-closed").SetFinishedAt(f.at).ClearNextCheckAt().ExecX(f.ctx)
	db.HcmCommand.Update().Where(hcmcommand.ResultRef(exec.InstructionKey)).SetOutcome("COMPLETED").ExecX(f.ctx)
}

// roleDrift 独立比对每次操作前后的真实快照，不使用总行数代替原主键对账。
func (f *fixture) roleDrift(t *testing.T, b archive, ev roleEvidence) {
	t.Helper()
	db := f.db.Client
	db.HcmGrant.UpdateOneID(ev.allow.ID).SetFieldPolicy([]byte(`{"salary":"full"}`)).SetCeiling([]byte(`["store-a","store-b"]`)).ExecX(f.ctx)
	wider := f.capture(t)
	diff := Compare(b.before, wider)
	if diff.CanSwitch() || !slices.Equal(diff.Changed, []Key{{hcmgrant.Table, ev.allow.ID}}) {
		t.Fatal("字段及可见范围扩大未识别", diff)
	}
	// 追加一笔实际业务事件，再独立对照丢失的拒绝行。
	event := db.HcmEvent.Create().SetTenantID(ev.deny.TenantID).SetBookID(ev.deny.BookID).SetActorKey("reviewer").
		SetObjectKey(fmt.Sprintf("role:%d", f.response.ID)).SetEventCode("ROLE_UPDATED").SetTraceID(rand.Text()).
		SetOutcome("COMPLETED").SetDetails([]byte("{}")).SaveX(f.ctx)
	added := f.capture(t)
	diff = Compare(wider, added)
	if diff.CanSwitch() || !slices.Equal(diff.Added, []Key{{hcmevent.Table, event.ID}}) {
		t.Fatal("角色变更增量未识别", diff)
	}
	f.roleOmission(t, added, ev.deny.ID)
}

// roleOmission 角色拒绝丢失和成员投影缺失分别阻断，同一份错误快照也不可直接切换。
func (f *fixture) roleOmission(t *testing.T, before Snapshot, deny int64) {
	t.Helper()
	db := f.db.Client
	db.HcmGrant.DeleteOneID(deny).ExecX(f.ctx)
	missing := f.capture(t)
	diff := Compare(before, missing)
	if diff.CanSwitch() || !slices.Equal(diff.Missing, []Key{{hcmgrant.Table, deny}}) {
		t.Fatal("显式拒绝丢失未识别", diff)
	}
	// 保留原业务分配，撤下平台投影，要求报告精确定位冲突的预约编号。
	db.MembershipRole.Update().Where(membershiprole.RoleID(f.response.ID)).SetStatus(membershiprole.StatusDisabled).ExecX(f.ctx)
	broken := f.capture(t)
	conflict := Compare(broken, broken)
	id := db.HcmMemberScope.GetX(f.ctx, f.future).AssignmentID
	if conflict.CanSwitch() || conflict.CanRestore() || !slices.Equal(conflict.Conflicts, []Key{{hcmassignment.Table, id}}) {
		t.Fatal("同一份有冲突的旧角色数据被放行", conflict)
	}
}
