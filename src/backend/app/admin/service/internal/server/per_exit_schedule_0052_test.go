// 同一原单在多个截止间切换，名册与实占应各按真实状态判断。
package server_test

import (
	"testing"
	"time"

	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0052RosterBoundary P31 在审、撤回、生效改期和取消分别按当时的现行安排查同一人。
func TestPER0052RosterBoundary(t *testing.T) {
	a := supportExit52(t)
	first := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	a.roster52(t, a.day.AddDate(0, 0, -1), 1)
	a.roster52(t, a.day, 0)
	approvalConfirm(t, a.reader, approvalAction(first, "WITHDRAW"))
	a.roster52(t, a.day, 0)
	sent := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.roster52(t, a.day, 1)
	// 取消前后的同一观察日分别移出和恢复在册。
	last := a.day.AddDate(0, 0, 4)
	a.roster52(t, last, 0)
	cancel := approvalConfirm(t, a.reader, a.change52("CANCEL_EXIT"))
	approvalConfirm(t, a.checker, approvalAction(cancel, "APPROVE"))
	a.roster52(t, last, 1)
	a.supportEnd52(t, 2)
	a.visibleLoan52(t, 1, 1)
	a.visibleLoan52(t, 2, 0)
}

// extendWindow52 授权覆盖第二次改期的业务日。
func (a *closing0017) extendWindow52(t *testing.T) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmDirectGrant.Update().SetValidUntil(time.Now().AddDate(0, 0, 14)).SetDateTo(a.day.AddDate(0, 0, 14)).AddVersion(1).ExecX(ctx)
}

// roster52 实际调用门店员工名册，不依赖数据库现行指针自行计算在职人数。
func (a *closing0017) roster52(t *testing.T, day time.Time, want int) {
	t.Helper()
	page := rosterQuery(t, a.reader, object{"day": day.Format(time.DateOnly), "employmentNo": a.job})
	if sizeOf(page["items"]) != want {
		t.Fatalf("%s 名册应有 %d，实际 %v", day.Format(time.DateOnly), want, page["total"])
	}
}

// TestPER0052Twice 同一单先延再提前，两次仅换代，确认时只从最后一次截止释放。
func TestPER0052Twice(t *testing.T) {
	a := supportExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := db.HcmPerSeat.Query().OnlyX(ctx)
	old := pendingAction(t, a.reader, a.change52("CANCEL_EXIT"))
	first := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	approvalConfirm(t, a.checker, approvalAction(first, "APPROVE"))
	a.reader.call(t, approvalPath+"change", old, 409)
	// 在最新安排上再操作，第一次的申请及批准不能重复占额。
	q := a.change52("RESCHEDULE_EXIT")
	q["exitChange"] = object{"lastDay": a.day.Format(time.DateOnly)}
	next := approvalConfirm(t, a.reader, q)
	approvalConfirm(t, a.checker, approvalAction(next, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	if cut.CutoffEpoch != 3 || !cut.LastDay.Equal(a.day) || db.HcmPerDelivery.Query().Where(d.State("CANCELLED")).CountX(ctx) != 2 || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("旧代仍有效或未确认提前退额")
	}
	a.finishTwice52(t, before.ID, before.Version)
	a.supportEnd52(t, 1)
	a.visibleLoan52(t, 0, 1)
	a.visibleLoan52(t, 1, 0)
}

// finishTwice52 两次改期后收到本代收权凭据，原岗在截止前仍有完整实占。
func (a *closing0017) finishTwice52(t *testing.T, id, version int64) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if seat := db.HcmPerSeat.Query().OnlyX(ctx); seat.ID != id || seat.Version != version {
		t.Fatal("未确认前改写实占")
	}
	row := db.HcmPerDelivery.Query().Where(d.State("PENDING")).OnlyX(ctx)
	db.HcmTenantGuard.Intercept(exitClock51(row.NextAt.Add(time.Minute)))
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: cut, task: row, at: row.NextAt.Add(time.Minute)})
	// 唯一实占必须恰好推进一个版本。
	q := entryAction(a.ready, "CONFIRM_EXIT")
	approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	if seat.State != "RELEASED" || seat.ValidUntil == nil || !seat.ValidUntil.Equal(a.day.AddDate(0, 0, 1)) || seat.ID != id || seat.Version != version+1 {
		t.Fatal("未按新截止唯一释放")
	}
}

// TestPER0052ReturnAfterCut P31、P93 跨截止时未批仍移出在册，改动退回才可确认。
func TestPER0052ReturnAfterCut(t *testing.T) {
	a := setupTermCatalog(t, func(items []object) []object {
		rows := exitCatalog52(items)
		return addReplacementReturn0054(rows)[:len(rows)+1]
	})
	a.day = a.day.AddDate(0, 0, 2)
	c := approvedExit0017(t, a)
	installPool0015(t, a.fixture)
	reasonVault0016(t, a.reader)
	perDirect(t, a.fixture, a.account, "exit_return")
	perDirect(t, a.fixture, a.userID, "reschedule_exit")
	perDirect(t, a.fixture, a.userID, "cancel_exit")
	c.grantConfirm51(t)
	c.extendWindow52(t)
	// 取消退回前后原截止、编制都保持。
	c.returnChange52(t, approvalConfirm(t, c.reader, c.change52("CANCEL_EXIT")))
	c.roster52(t, c.day, 0)
	c.crossReturn52(t)
}

// crossReturn52 未经经办补核的跨日改动仍能退回，等待时不得直接确认。
func (a *closing0017) crossReturn52(t *testing.T) {
	sent := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	a.pastDue52(t)
	a.roster52(t, a.day, 0)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	a.returnChange52(t, sent)
	a.roster52(t, a.day, 0)
	a.roster52(t, a.day.AddDate(0, 0, -1), 1)
	approvalConfirm(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	a.assertConfirmed51(t)
}

// returnChange52 退回命令重放也不能释放原工作。
func (a *closing0017) returnChange52(t *testing.T, sent object) {
	back := approvalAction(sent, "RETURN")
	back["reason"] = "原安排仍有效"
	approvalConfirm(t, a.checker, back)
	a.checker.call(t, approvalPath+"change", back, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerExitCurrent.Query().OnlyX(ctx).CutoffEpoch != 1 || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("退回提前变更或释放")
	}
}

// TestPER0052CrossReschedule P93、P108 过旧截止后补核并延后，原停权不重发，跨日恢复在册。
func TestPER0052CrossReschedule(t *testing.T) {
	a := supportExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	sent := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	a.pastDue52(t)
	a.roster52(t, a.day, 0)
	// 生效后按新截止计人，支援的自然终点仍有效。
	a.requireRecheck52(t, sent)
	a.roster52(t, a.day, 1)
	a.roster52(t, a.day.AddDate(0, 0, 3), 1)
	a.roster52(t, a.day.AddDate(0, 0, 4), 0)
	a.supportEnd52(t, 2)
	a.visibleLoan52(t, 1, 1)
	a.visibleLoan52(t, 2, 0)
	if db.HcmPerDelivery.Query().Where(d.State("SUCCESS")).CountX(ctx) != 1 || db.HcmPerDelivery.Query().Where(d.State("PENDING")).CountX(ctx) != 1 || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("已停权历史或唯一实占被改写")
	}
}
