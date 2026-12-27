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
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// cutKeyText 以非空文本展示截止键，便于核对替代继承。
func cutKeyText(key *string) string {
	if key == nil {
		return ""
	}
	return *key
}

// TestPER0053NewOwnerRace 恢复后失去原经办和批准权仍可办理，当前提交人失权时不可代办。
func TestPER0053NewOwnerRace(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	cut := a.changeOwner53(t, done)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	next := db.HcmPerDelivery.Query().Where(d.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	a.expirePrevious53(t, cut)
	db.HcmTenantGuard.Intercept(exitClock51(next.NextAt.Add(time.Minute)))
	a.writeFixtureCut(t, cut, next, next.NextAt.Add(time.Minute))
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	db.HcmDirectGrant.Update().Where(g.ItemID("per.exit"), g.BindingID(cut.SubmitBindingID)).SetDateTo(a.day.AddDate(0, 0, 14)).AddVersion(1).ExecX(ctx)
	// 两个请求只可关账一次。
	pair := *a.approvalEnv
	pair.reader, pair.checker = a.officer, a.officer
	pair.compete(t, pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT")), pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT")))
	a.onceAgain53(t, cut)
	if db.HcmPerExitCurrent.Query().CountX(ctx) != 2 {
		t.Fatal("再次确认产生了额外安排")
	}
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
	if db.HcmPerExitCurrent.Query().Where(c.State("CONFIRMED")).CountX(ctx) != 2 || db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("SUCCESS")).CountX(ctx) != 2 || db.HcmPerSeat.Query().Where(s.State("RELEASED")).CountX(ctx) != 2 || db.HcmPerHandoff.Query().CountX(ctx) != 7 || !db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil.Equal(cut.LastDay.AddDate(0, 0, 1)) {
		t.Fatal("再次确认重复停权、释放、交接或提前截止")
	}
}

// TestPER0052RestoredOrder P117 再改期退回仍认原截止，生效只换截止，不替换已失权的提出人。
func TestPER0052RestoredOrder(t *testing.T) {
	a, done := restoredCatalog53(t, 0, func(items []object) []object {
		rows := exitCatalog53(items)
		return addReplacementReturn0054(rows)[:len(rows)+1]
	})
	cut := a.changeOwner53(t, done)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	perDirect(t, a.fixture, a.userID, "reschedule_exit")
	perDirect(t, a.fixture, a.account, "exit_return")
	a.extendWindow52(t)
	db.HcmPersonBinding.UpdateOneID(cut.SubmitBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	// 经办甲可以提出改期，无权取代乙成为新安排的提交人。
	next := a.day.AddDate(0, 0, 1)
	a.returnThenApply53(t, cut, next)
	row := db.HcmPerExitCurrent.GetX(ctx, cut.ID)
	if row.SubmitBindingID != cut.SubmitBindingID || !row.LastDay.Equal(next) || row.CutoffEpoch != cut.CutoffEpoch+1 {
		t.Fatal("改期替换了应当另行办理替代的提交人或沿用旧日期")
	}
	a.roster52(t, next, 1)
	a.roster52(t, next.AddDate(0, 0, 1), 0)
	a.replaceChanged53(t, next)
}

// returnThenApply53 退回时检查旧安排仍覆盖新截止，重新申请后才改动。
func (a *closing0017) returnThenApply53(t *testing.T, cut *ent.HcmPerExitCurrent, next time.Time) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := a.change52("RESCHEDULE_EXIT")
	q["exitChange"] = object{"lastDay": next.Format(time.DateOnly)}
	sent := approvalConfirm(t, a.reader, q)
	back := approvalAction(sent, "RETURN")
	back["reason"] = "按原日期办理"
	approvalConfirm(t, a.checker, back)
	a.roster52(t, cut.LastDay, 1)
	row := db.HcmPerExitCurrent.GetX(ctx, cut.ID)
	if row.CutoffEpoch != cut.CutoffEpoch || !row.LastDay.Equal(cut.LastDay) || row.SubmitBindingID != cut.SubmitBindingID {
		t.Fatal("退回动了原安排")
	}
	// 旧键只能回读第一次送审，新的申请独立审。
	q = a.change52("RESCHEDULE_EXIT")
	q["exitChange"] = object{"lastDay": next.Format(time.DateOnly)}
	again := approvalConfirm(t, a.reader, q)
	approvalConfirm(t, a.checker, approvalAction(again, "APPROVE"))
}

// replaceChanged53 乙仍永久失权时，丁只能接手刚获批的新截止，不能回到原来的离职日。
func (a *closing0017) replaceChanged53(t *testing.T, next time.Time) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	other := independentOfficer0054(t, a)
	owner := db.HcmPersonBinding.Query().Where(b.PersonKey("m4")).OnlyX(ctx)
	perDirect(t, a.fixture, owner.UserID, "exit")
	perDirect(t, a.fixture, owner.UserID, "exit_replace")
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	perDirect(t, a.fixture, a.account, "confirm_exit")
	a.extendWindow52(t)
	// 独立核实、替代审批和再次确认均只认新日期。
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	sent := approvalConfirm(t, other, entryAction(a.ready, "EXIT_REPLACE"))
	a.reader.call(t, approvalPath+"preview", a.change52("RESCHEDULE_EXIT"), 409)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	active := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	if !active.LastDay.Equal(next) || active.SubmitBindingID != owner.ID {
		t.Fatal("替代未接续新安排")
	}
	a.confirmChanged53(t, active, ready)
}

// confirmChanged53 恢复后的第一次截止被改期取消，另两次实际停权均只成功一次。
func (a *closing0017) confirmChanged53(t *testing.T, active *ent.HcmPerExitCurrent, ready object) {
	t.Helper()
	a.nextCut0054(t, active)
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	q := entryAction(ready, "CONFIRM_EXIT")
	approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	a.onceAgain53(t, active)
	a.verifyChanged53(t, active)
}

// verifyChanged53 替代未执行原意图时按当前安排另立新键，旧意图取消且同代截止不变。
func (a *closing0017) verifyChanged53(t *testing.T, active *ent.HcmPerExitCurrent) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	prior := db.HcmPerExitCurrent.Query().Where(c.State("REPLACED")).OnlyX(ctx)
	expected := fmt.Sprintf("EXIT-%d-%d-%d", active.EmploymentID, active.RevisionID, active.CutoffEpoch)
	n := db.HcmPerExitCurrent.Query().CountX(ctx)
	if n != 3 || prior.ClosedAt == nil || prior.CutoffEpoch != active.CutoffEpoch || prior.CutKey == nil || active.CutKey == nil ||
		*prior.CutKey == *active.CutKey || *active.CutKey != expected {
		t.Fatalf("替代未按同代截止封存上一责任人：count=%d prior=%d/%s/%d/%s closed=%v active=%d/%s/%d/%s expect=%s",
			n, prior.ID, prior.State, prior.CutoffEpoch, cutKeyText(prior.CutKey), prior.ClosedAt, active.ID, active.State, active.CutoffEpoch, cutKeyText(active.CutKey), expected)
	}
	// 生效两次，改期和替代各取消一次旧意图。同一键重试不增发交接、跟进或停权。
	cuts := db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"))
	if cuts.Clone().CountX(ctx) != 4 || cuts.Where(d.State("CANCELLED")).CountX(ctx) != 2 || db.HcmPerFollowup.Query().CountX(ctx) != len(exitList()) {
		t.Fatalf("废弃投递未保留或重复交接：all=%d cancelled=%d followup=%d", cuts.Clone().CountX(ctx), cuts.Where(d.State("CANCELLED")).CountX(ctx), db.HcmPerFollowup.Query().CountX(ctx))
	}
}
