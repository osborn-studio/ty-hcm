// P116 甲提交原离职、乙申请延后、丙独立批准，后续只按新安排判断。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0053NewOwnerRace 恢复后失去原经办和批准权仍可办理，当前提交人失权时不可代办。
func TestPER0053NewOwnerRace(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	cut := a.changeOwner53(t, done)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	next := db.HcmPerDelivery.Query().Where(d.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	a.expirePrevious53(t, cut)
	db.HcmTenantGuard.Intercept(exitClock51(next.NextAt.Add(time.Minute)))
	db.HcmPerExitCurrent.UpdateOne(cut).SetCutAt(next.NextAt).AddVersion(1).ExecX(ctx)
	db.HcmPerDelivery.UpdateOne(next).SetState("SUCCESS").SetReceiptKey("only-current").SetReceiptRef("current-proof").SetAttempt(1).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	db.HcmDirectGrant.Update().Where(g.ItemID("per.exit"), g.BindingID(cut.SubmitBindingID)).SetDateTo(a.day.AddDate(0, 0, 14)).AddVersion(1).ExecX(ctx)
	// 两个请求只可关账一次。
	pair := *a.approvalEnv
	pair.reader, pair.checker = a.officer, a.officer
	pair.compete(t, pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT")), pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT")))
	a.onceAgain53(t, cut)
}

// changeOwner53 实际恢复前后回读原离职和更正凭据。
func (a *closing0017) changeOwner53(t *testing.T, done object) *ent.HcmPerExitCurrent {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	uid := float64(db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx))
	grantExit53(t, a.fixture, uid, "restore_exit")
	grantExit53(t, a.fixture, uid, "exit")
	db.HcmDirectGrant.Update().SetValidUntil(time.Now().AddDate(0, 0, 14)).SetDateTo(a.day.AddDate(0, 0, 14)).AddVersion(1).ExecX(ctx)
	q := correction53(done, a.day.AddDate(0, 0, 3).Format(time.DateOnly))
	sent := approvalConfirm(t, a.officer, q)
	approve := approvalAction(sent, "APPROVE")
	approvalConfirm(t, a.checker, approve)
	// 提交命令、批准命令和原确认均回读原结果。
	a.officer.call(t, approvalPath+"change", done["confirmationKey"].(object), 200)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.checker.call(t, approvalPath+"change", approve, 200)
	return a.pendingOwner53(t)
}

// pendingOwner53 新审批、执行、参与人均使用本次真实的提出与批准绑定。
func (a *closing0017) pendingOwner53(t *testing.T) *ent.HcmPerExitCurrent {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	r := db.HcmRevision.GetX(ctx, cut.RevisionID)
	exec := db.HcmExecution.Query().Where(e.RevisionID(r.ID)).OnlyX(ctx)
	submit := db.HcmPerInvolvement.Query().Where(i.RevisionID(r.ID), i.RoleCode("SUBMITTER")).OnlyX(ctx)
	check := db.HcmPerInvolvement.Query().Where(i.RevisionID(r.ID), i.RoleCode("APPROVER")).OnlyX(ctx)
	if cut.State != "PENDING" || submit.ActorKey != "m3" || check.ActorKey != "m2" || submit.BindingID == *a.row.SubmitterBindingID || check.BindingID == *a.row.SubmitterBindingID || submit.BindingID != cut.SubmitBindingID || submit.BindingID != *r.SubmitterBindingID || exec.InitiatorBindingID != cut.SubmitBindingID {
		t.Fatal("新安排沿用了甲或混淆乙丙的绑定")
	}
	// 从新执行生成后续实际请求。
	a.ready = object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": "1", "version": fmt.Sprint(r.Version), "generation": 0, "executionVersion": fmt.Sprint(exec.Version)}
	return cut
}

// expirePrevious53 甲、丙在恢复后失权，乙先失权再恢复本人同一绑定。
func (a *closing0017) expirePrevious53(t *testing.T, cut *ent.HcmPerExitCurrent) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmDirectGrant.Update().Where(g.Or(g.ItemIDIn("per.restore_exit_approve", "per.exit_approve"), g.And(g.ItemID("per.exit"), g.BindingID(*a.row.SubmitterBindingID)))).SetDateTo(a.day).AddVersion(1).ExecX(ctx)
	grant := db.HcmDirectGrant.Query().Where(g.ItemID("per.exit"), g.BindingID(cut.SubmitBindingID)).OnlyX(ctx)
	grant.Update().SetDateTo(a.day).AddVersion(1).ExecX(ctx)
}

// onceAgain53 再确认只退本次增量，不重发原交接和停权。
func (a *closing0017) onceAgain53(t *testing.T, cut *ent.HcmPerExitCurrent) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerExitCurrent.Query().CountX(ctx) != 2 || db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("SUCCESS")).CountX(ctx) != 2 || db.HcmPerSeat.Query().Where(s.State("RELEASED")).CountX(ctx) != 2 || db.HcmPerHandoff.Query().CountX(ctx) != 7 || !db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil.Equal(cut.LastDay.AddDate(0, 0, 1)) {
		t.Fatal("再次确认重复停权、释放、交接或提前截止")
	}
}
