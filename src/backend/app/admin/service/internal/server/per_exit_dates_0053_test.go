// 按实际当地日逐日读名册，编制另按确认和恢复事务核对。
package server_test

import (
	"testing"
	"time"

	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0053RestoreDates P34、P69、P92 逾期未确认前拒改，确认再延后只补原主岗。
func TestPER0053RestoreDates(t *testing.T) {
	a := supportExit52(t)
	grant := &transferEnv{termEnv: a.termEnv}
	for _, store := range []string{"a", "b"} {
		grant.transferGrant(t, a.userID, "restore_exit", store)
		grant.transferGrant(t, a.account, "restore_exit_approve", store)
	}
	a.extendWindow52(t)
	a.nextExitRule51(t)
	a.extraSlices51(t)
	// 旧截止日到时停权，第 3 个不在册日才实际确认。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	delivery := db.HcmPerDelivery.Query().OnlyX(ctx)
	due := delivery.NextAt
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: cut, task: delivery, at: due})
	db.HcmTenantGuard.Intercept(exitClock51(due.AddDate(0, 0, 2).Add(2 * time.Hour)))
	a.reader.call(t, approvalPath+"preview", a.change52("RESCHEDULE_EXIT"), 409)
	a.lastActive53(t)
	a.lateConfirm53(t)
}

// lastActive53 末日在派出店有主、兼两段，在接收店仍有支援，但只有一份雇佣。
func (a *closing0017) lastActive53(t *testing.T) {
	t.Helper()
	last := a.day.AddDate(0, 0, -1)
	a.roster52(t, last, 2)
	a.visibleLoan52(t, -1, 1)
	rows := rosterQuery(t, a.reader, object{"day": last.Format(time.DateOnly), "employmentNo": a.job, "grain": "EMPLOYMENT"})
	if sizeOf(rows["items"]) != 1 {
		t.Fatal("主兼两段重复计算雇佣")
	}
}

// lateConfirm53 停权前后均按原截止显示；离职只有实际确认才从截止退额。
func (a *closing0017) lateConfirm53(t *testing.T) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	for n := 0; n <= 2; n++ {
		a.roster52(t, a.day.AddDate(0, 0, n), 0)
	}
	a.visibleLoan52(t, 0, 0)
	if db.HcmPerSeat.Query().Where(u.State("USED")).CountX(ctx) != 3 {
		t.Fatal("确认之前已经退额")
	}
	done := approvalConfirm(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	if db.HcmPerSeat.Query().Where(u.State("USED")).ExistX(ctx) || db.HcmPerSegment.Query().Where(s.ValidUntil(a.day)).CountX(ctx) != 3 {
		t.Fatal("主兼岗与支援没有同步追溯至原截止")
	}
	// 原末日次日开始延到将来，不恢复支援、兼岗或者旧授权。
	last := a.day.AddDate(0, 0, 6)
	sent := approvalConfirm(t, a.reader, correction53(done, last.Format(time.DateOnly)))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.afterExtension53(t, last)
}

// afterExtension53 原工作连续，仅主岗占原先空档，其他段保持终态。
func (a *closing0017) afterExtension53(t *testing.T, last time.Time) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	for day := a.day; !day.After(last); day = day.AddDate(0, 0, 1) {
		a.roster52(t, day, 1)
	}
	a.roster52(t, last.AddDate(0, 0, 1), 0)
	a.visibleLoan52(t, 0, 0)
	used := db.HcmPerSeat.Query().Where(u.State("USED")).OnlyX(ctx)
	primary := db.HcmPerSegment.Query().Where(s.Kind("PRIMARY")).OnlyX(ctx)
	if used.SegmentID == nil || *used.SegmentID != primary.ID || !used.ValidFrom.Equal(a.day) || db.HcmPerSegment.Query().Where(s.KindNEQ("PRIMARY"), s.ValidUntil(a.day)).CountX(ctx) != 2 {
		t.Fatal("恢复错占其他段名额或自动恢复兼岗支援")
	}
}

// TestPER0052LostApplicant P112 同一人提出两单后失权，批准失败不提前撤掉原停权意图。
func TestPER0052LostApplicant(t *testing.T) {
	a := futureExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	sent := approvalConfirm(t, a.reader, a.change52("CANCEL_EXIT"))
	old := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	db.HcmPersonBinding.UpdateOneID(*a.row.SubmitterBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"change", old, 409)
	if db.HcmPerDelivery.Query().OnlyX(ctx).State != "PENDING" || db.HcmPerExitCurrent.Query().OnlyX(ctx).State != "PENDING" || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("取消失败仍提前释放或关闭原截止")
	}
}

// supportEnd52 P69、P108 提前只缩到新截止，延后及取消均不得延长自然到期的支援。
func (a *closing0017) supportEnd52(t *testing.T, offset int) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerSegment.Query().Where(s.Kind("SECONDMENT")).OnlyX(ctx)
	if row.ValidUntil == nil || !row.ValidUntil.Equal(a.day.AddDate(0, 0, offset)) {
		t.Fatal("支援未按实际终点结束", row.ValidUntil)
	}
}
