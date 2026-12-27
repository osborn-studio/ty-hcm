// 验证原确认、另一人恢复、最新提交人失权和接续离职的真实链路。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// restoredOwner0054 原申请人甲已经确认，乙重新送审延期，丙独立批准。
func restoredOwner0054(t *testing.T) (*closing0017, *ent.HcmPerExitCurrent) {
	t.Helper()
	a, done := restoredEnv53(t, -3)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmPersonBinding.Query().Where(b.PersonKey("m3")).OnlyX(ctx)
	grantExit53(t, a.fixture, agent.UserID, "restore_exit")
	grantExit53(t, a.fixture, agent.UserID, "exit")
	reasonVault0016(t, a.officer)
	last := a.day.AddDate(0, 0, 3).Format(time.DateOnly)
	sent := approvalConfirm(t, a.officer, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 取实际恢复生成的新批准修订，不拼造工作或审批。
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	if cut.SubmitBindingID != agent.ID || cut.LastDay.Format(time.DateOnly) != last || cut.RevisionID == a.row.ID {
		t.Fatal("实际恢复仍沿用原提交人")
	}
	a.row = db.HcmRevision.GetX(ctx, cut.RevisionID)
	exec := db.HcmExecution.Query().Where(e.RevisionID(cut.RevisionID)).OnlyX(ctx)
	a.ready = object{"caseId": fmt.Sprint(a.row.CaseID), "revisionNo": "1", "version": fmt.Sprint(a.row.Version), "generation": 0, "executionVersion": fmt.Sprint(exec.Version)}
	return a, cut
}

// TestPER0054AfterRecovery 乙永久失权，另一人独立核实，丁替代并于次日确认，不重发旧交接。
func TestPER0054AfterRecovery(t *testing.T) {
	a, cut := restoredOwner0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	other := independentOfficer0054(t, a)
	newOwner := db.HcmPersonBinding.Query().Where(b.PersonKey("m4")).OnlyX(ctx)
	perDirect(t, a.fixture, newOwner.UserID, "exit")
	perDirect(t, a.fixture, newOwner.UserID, "exit_replace")
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	perDirect(t, a.fixture, a.account, "confirm_exit")
	db.HcmPersonBinding.UpdateOneID(cut.SubmitBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	// 未确认前替代仍须保持当前批准日和首份交接来源。
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	sent := approvalConfirm(t, other, entryAction(a.ready, "EXIT_REPLACE"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.reconfirm0054(t, ready, newOwner.ID)
}

// reconfirm0054 跨过第二个实际截止，成功收权后只结清本次占用。
func (a *closing0017) reconfirm0054(t *testing.T, ready object, owner int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	current := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	if current.SubmitBindingID != owner {
		t.Fatal("替代责任人未生效")
	}
	a.nextCut0054(t, current)
	// 旧安排不能再确认。
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	a.confirmLatest0054(t, a.checker, ready)
}

// nextCut0054 对新截止单独登记成功证据。
func (a *closing0017) nextCut0054(t *testing.T, current *ent.HcmPerExitCurrent) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	delivery := db.HcmPerDelivery.Query().Where(d.InstructionKey(*current.CutKey)).OnlyX(ctx)
	db.HcmTenantGuard.Intercept(exitClock51(delivery.NextAt.Add(time.Minute)))
	db.HcmPerExitCurrent.UpdateOne(current).SetCutAt(delivery.NextAt).AddVersion(1).ExecX(ctx)
	db.HcmPerDelivery.UpdateOne(delivery).SetState("SUCCESS").SetReceiptKey("ack2").SetReceiptRef("proof2").SetAttempt(1).AddVersion(1).ExecX(ctx)
}

// confirmLatest0054 仅实际确认时核验现提交人，重放不重新生成任何旧事项。
func (a *closing0017) confirmLatest0054(t *testing.T, signer *fixture, ready object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := entryAction(ready, "CONFIRM_EXIT")
	approvalConfirm(t, signer, q)
	signer.call(t, approvalPath+"change", q, 200)
	if db.HcmPerHandoff.Query().CountX(ctx) != len(exitList()) || db.HcmPerFollowup.Query().CountX(ctx) != len(exitList()) || db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("SUCCESS")).CountX(ctx) != 2 || db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("PENDING")).ExistX(ctx) {
		t.Fatal("再次确认重复交接、计期或停权")
	}
}

// TestPER0054RecoveryOwner 原经办和已完成审批人后来失权，不影响乙复权后由另一人确认。
func TestPER0054RecoveryOwner(t *testing.T) {
	a, cut := restoredOwner0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	signer := independentOfficer0054(t, a)
	member := db.HcmPersonBinding.Query().Where(b.PersonKey("m4")).OnlyX(ctx)
	perDirect(t, a.fixture, member.UserID, "confirm_exit")
	// 真实撤销最新提交人的离职授权，结束原经办和审批人的绑定。
	grant := db.HcmDirectGrant.Query().Where(g.BindingID(cut.SubmitBindingID), g.ItemID("per.exit"), g.RevokedAtIsNil()).OnlyX(ctx)
	q := directRequest(t, a.fixture, grant.UserID, "REVOKE")
	q["recordId"], q["recordVersion"] = grant.ID, grant.Version
	directCommit(t, a.fixture, q)
	db.HcmPersonBinding.Update().Where(b.PersonKeyIn("m1", "m2")).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.nextCut0054(t, cut)
	signer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	perDirect(t, a.fixture, grant.UserID, "exit")
	a.confirmLatest0054(t, signer, a.ready)
}
