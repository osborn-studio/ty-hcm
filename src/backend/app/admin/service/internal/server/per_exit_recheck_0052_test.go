// 经办和独立审批人分别核实送审时及办理日的恢复事实。
package server_test

import (
	"fmt"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	pf "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
	"time"
)

// TestPER0052ApplicantDay 原业务日未跨截止，批准时已经实际停权，审批人刷新不能跳过经办补核。
func TestPER0052ApplicantDay(t *testing.T) {
	a := futureExit52(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	db.HcmDirectGrant.Update().SetValidUntil(time.Now().AddDate(0, 0, 7)).SetDateTo(a.day.AddDate(0, 0, 7)).AddVersion(1).ExecX(ctx)
	sent := approvalConfirm(t, a.reader, a.change52("CANCEL_EXIT"))
	d := db.HcmPerDelivery.Query().OnlyX(ctx)
	db.HcmTenantGuard.Intercept(exitClock51(d.NextAt.Add(time.Minute)))
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: cut, task: d, at: d.NextAt.Add(time.Minute)})
	a.requireRecheck52(t, sent)
	if db.HcmPerExitCurrent.Query().OnlyX(ctx).State != "CANCELLED" {
		t.Fatal("跨日补核未生效")
	}
}

// TestPER0053ApplicantCard 新的现卡版本不能被审批人的新预览直接采用。
func TestPER0053ApplicantCard(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	cmd := db.HcmCommand.Query().FirstX(ctx)
	prior := db.HcmPerProfile.Create().SetTenantID(1).SetPersonID(p.ID).SetFieldCode("CARD").SetEdition(1).SetActiveFrom(time.Now().Add(-time.Hour)).SetCommandID(cmd.ID).SaveX(ctx)
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	old := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	// 送审后换卡，旧核查和批准预览同时失效。
	at := time.Now().UTC().Truncate(time.Microsecond)
	db.HcmPerProfile.UpdateOne(prior).SetActiveUntil(at).AddVersion(1).ExecX(ctx)
	current := db.HcmPerProfile.Create().SetTenantID(1).SetPersonID(p.ID).SetFieldCode("CARD").SetEdition(2).SetActiveFrom(at).SetCommandID(cmd.ID).SaveX(ctx)
	a.checker.call(t, approvalPath+"change", old, 409)
	a.requireRecheck52(t, sent)
	if db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef != nil || db.HcmPerProfile.Query().Where(pf.ActiveUntilIsNil()).OnlyIDX(ctx) != current.ID || db.HcmPerProfile.Query().CountX(ctx) != 2 {
		t.Fatal("恢复未生效或旧卡重新启用")
	}
}

// requireRecheck52 经办补核才恢复批准，原单、版本和任务不变。
func (a *closing0017) requireRecheck52(t *testing.T, sent object) {
	t.Helper()
	blocked := a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	if !strings.Contains(fmt.Sprint(blocked), "核查") {
		t.Fatal("审批未说明暂停原因", blocked)
	}
	q := approvalAction(sent, "RECHECK_EXIT")
	a.checker.call(t, approvalPath+"preview", q, 403)
	r := approvalConfirm(t, a.reader, q)
	if r["state"] != "PENDING" || r["version"] != sent["version"] || r["caseId"] != sent["caseId"] {
		t.Fatal("补核改写原申请")
	}
	a.reader.call(t, approvalPath+"change", q, 200)
	a.recheckAgain52(t, sent, q)
}

// recheckAgain52 再补一次相同事实也须绑定新的批准预览。
func (a *closing0017) recheckAgain52(t *testing.T, sent, q object) {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	stale := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	approvalConfirm(t, a.reader, approvalAction(sent, "RECHECK_EXIT"))
	a.checker.call(t, approvalPath+"change", stale, 409)
	if db.HcmPerEvidence.Query().Where(hcmperevidence.EventKeyHasPrefix("EXIT_RECHECK-")).CountX(ctx) != 3 {
		t.Fatal("未按原申请保留核查或重放重复写入")
	}
	a.lossBeforeApproval53(t, sent)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	if r := a.reader.call(t, approvalPath+"change", q, 200); r["state"] != "PENDING" || r["version"] != sent["version"] {
		t.Fatal("重放不是原补核回执")
	}
}

// lossBeforeApproval53 P111 临时收回批准权，不得凭旧预览改变原安排、交接和占用。
func (a *closing0017) lossBeforeApproval53(t *testing.T, sent object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	key := "per.exit_approve"
	if db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef != nil {
		key = "per.restore_exit_approve"
	}
	grant := db.HcmDirectGrant.Query().Where(g.ItemID(key), g.ObjectID("a")).OnlyX(ctx)
	old := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	count := db.HcmPerHandoff.Query().CountX(ctx)
	// 同一审批人的授权窗口暂时移出本次业务日期。
	grant.Update().SetDateFrom(a.day.AddDate(0, 0, 8)).SetDateTo(a.day.AddDate(0, 0, 9)).AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"change", old, 403)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	if db.HcmPerExitCurrent.Query().OnlyX(ctx).Version != cut.Version || db.HcmPerSeat.Query().OnlyX(ctx).Version != seat.Version || db.HcmPerHandoff.Query().CountX(ctx) != count {
		t.Fatal("审批人失权仍动了原件、交接或编制")
	}
	grant.Update().SetDateFrom(grant.DateFrom).SetDateTo(grant.DateTo).AddVersion(1).ExecX(ctx)
}
