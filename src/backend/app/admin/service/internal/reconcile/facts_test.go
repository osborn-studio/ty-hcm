// 按企业、账套、成员、角色、绑定和时间构造有效及预约业务事实。
package reconcile

import (
	"crypto/rand"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/memberwrite"
)

// reservation 区分平台角色关系与未来生效的业务范围，保留预约撤销时刻。
func (f *fixture) reservation(t *testing.T) {
	tx, err := f.db.Client.Tx(f.ctx)
	check(t, err)
	defer cleanup.Finish(tx.Rollback)
	a := f.actor
	f.affiliation(tx)
	// 用账套服务建立分配、预约范围及唯一投影。
	in := memberwrite.Input{TenantID: int64(a.TenantID), BookID: a.BookID, MembershipID: int64(a.MembershipID),
		ActorID: int64(a.UserID), RoleID: int64(f.response.ID), BindingID: f.binding, At: f.at,
		From: f.at.Add(24 * hour), Until: f.at.Add(48 * hour), Reason: "预约分配"}
	in.Scopes = []memberwrite.Scope{f.scope(tx, in)}
	id, err := memberwrite.Apply(f.ctx, tx, in)
	check(t, err)
	// 模拟旧库已有的预约撤销，不改首管的有效范围。
	f.future = tx.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(id)).OnlyIDX(f.ctx)
	tx.HcmAssignment.UpdateOneID(id).SetRevokedAt(f.at.Add(32 * hour)).ExecX(f.ctx)
	tx.HcmMemberScope.UpdateOneID(f.future).SetRevokedAt(f.at.Add(32 * hour)).ExecX(f.ctx)
	check(t, tx.Commit())
}

// affiliation 固定同一成员的组织和岗位归属，均用平台稳定编号。
func (f *fixture) affiliation(tx *ent.Tx) {
	a := f.actor
	org := tx.OrgUnit.Create().SetTenantID(a.TenantID).SetCode("office").SetName("联验部门").SetType("DEPARTMENT").SetStatus("ON").SaveX(f.ctx)
	job := tx.Position.Create().SetTenantID(a.TenantID).SetCode("duty").SetName("联验岗").SetOrgUnitID(org.ID).SetType("REGULAR").SetStatus("ON").SaveX(f.ctx)
	// 同时保全组织和岗位关系，不用组织名称关联。
	tx.MembershipOrgUnit.Create().SetTenantID(a.TenantID).SetMembershipID(a.MembershipID).SetOrgUnitID(org.ID).SetStatus("ACTIVE").ExecX(f.ctx)
	tx.MembershipPosition.Create().SetTenantID(a.TenantID).SetMembershipID(a.MembershipID).SetPositionID(job.ID).SetStatus("ACTIVE").ExecX(f.ctx)
}

// scope 使用单独的业务权限和菜单，未借用平台管理权限。
func (f *fixture) scope(tx *ent.Tx, a memberwrite.Input) memberwrite.Scope {
	p := tx.Permission.Create().SetCode("sample:verify").SetName("核对").SetStatus("ON").SaveX(f.ctx)
	m := tx.Menu.Create().SetName("Verify").SetPath("/verify").SetStatus("ON").SaveX(f.ctx)
	tx.PermissionMenu.Create().SetPermissionID(p.ID).SetMenuID(m.ID).ExecX(f.ctx)
	g := tx.HcmGrant.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(a.RoleID).
		SetRuleKey("verify").SetPermissionID(int64(p.ID)).SetMenuID(int64(m.ID)).SetMenuEnabled(true).
		SetEffect("ALLOW").SetResourceCode("record").SetActionCode("verify").SetFieldPolicy([]byte("{}")).
		SetStateSet([]byte(`["ENABLED"]`)).SetCeiling([]byte(`["store-a"]`)).SetReason("核准").
		SetValidFrom(a.From).SetValidUntil(a.Until).SaveX(f.ctx)
	// 明确保留预约范围和来源版本。
	return memberwrite.Scope{GrantID: g.ID, Kind: "STORE", Key: "store-a", Source: "v1", DateFrom: a.From, DateTo: a.Until}
}

// execution 创建已尝试一次、结果未知的原指令，演练过程中不访问任何外部渠道。
func (f *fixture) execution(t *testing.T) {
	tx, err := f.db.Client.Tx(f.ctx)
	check(t, err)
	defer cleanup.Finish(tx.Rollback)
	row := f.approved(tx)
	// 执行只等待按原号核查，不能从头发起。
	instruction := rand.Text()
	digest := strings.Repeat("b", 64)
	tx.HcmExecution.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.ID).
		SetInitiatorBindingID(f.binding).SetOwnerMemberID(row.OwnerMemberID).SetInstructionKey(instruction).
		SetExecutorKey("local").SetHandlerCode("verify").SetEffectKey("only-effect").SetInputDigest(digest).
		SetDueAt(f.at).SetAttemptNo(1).SetState("CHECKING").SetNextCheckAt(f.at.Add(hour)).ExecX(f.ctx)
	f.accept(tx, row, instruction, digest)
	check(t, tx.Commit())
}

// approved 在同一事务保存流程依据、原始单据和批准修订，满足原单的延迟外键。
func (f *fixture) approved(tx *ent.Tx) *ent.HcmRevision {
	a := f.actor
	rule := tx.HcmFlowRule.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).
		SetBusinessCode("review").SetCompanyKey("company").SetRuleKey("verify").SetFormKey("review").
		SetValidFrom(f.at.Add(-hour)).SetValidUntil(f.at.Add(48 * hour)).SetPublishedBy(int64(a.UserID)).
		SetPublishedAt(f.at.Add(-hour)).SetScopeSpec([]byte("{}")).SetNodes([]byte(`["verify"]`)).SaveX(f.ctx)
	c := tx.HcmCase.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetCompanyKey("company").
		SetBusinessCode("review").SetObjectKey("source").SaveX(f.ctx)
	// 冻结经办人身份和已获批单据。
	return tx.HcmRevision.Create().SetTenantID(c.TenantID).SetBookID(c.BookID).SetCaseID(c.ID).
		SetRevisionNo(1).SetOwnerMemberID(int64(a.MembershipID)).SetOwnerBindingID(f.binding).
		SetFormKey("review").SetFormVersion("v1").SetPayload([]byte("{}")).SetFlowRuleID(rule.ID).
		SetSnapshot([]byte("{}")).SetSubmitterBindingID(f.binding).SetSubmittedAt(f.at.Add(-hour)).
		SetAcceptNo(rand.Text()).SetApprovalState("APPROVED").SetDecidedAt(f.at).SaveX(f.ctx)
}

// accept 受理号、原指令和审计共用同一事务，回查时核对原编号。
func (f *fixture) accept(tx *ent.Tx, row *ent.HcmRevision, key, digest string) {
	c := tx.HcmCommand.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetActorKey("operator").
		SetActionCode("VERIFY").SetObjectKey("source").SetRequestKey(rand.Text()).SetRequestDigest(digest).
		SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef(key).SaveX(f.ctx)
	tx.HcmEvent.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetCommandID(c.ID).
		SetTraceID(c.TraceID).SetObjectKey(c.ObjectKey).SetActorKey(c.ActorKey).SetEventCode("VERIFY_ACCEPTED").
		SetOutcome(c.Outcome).SetDetails([]byte("{}")).ExecX(f.ctx)
}
