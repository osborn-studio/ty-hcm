// 实到锁定必须留独立受阻依据，解锁只回到重新查验。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// TestPER0041ActualLockHTTP 实际日期锁定保留报到、查验与受阻结果，重开只认新签。
func TestPER0041ActualLockHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	arrivalLock44(t, f.x, f.registeredExecution, f.x.firstDay)
	report := f.report42(t, f.x.firstDay, "门店报到")
	f.signVisit(t, f.reader, report)
	f.reader.call(t, datePath41+"submit", f.input(0, "locked-date"), 409)
	f.checkDateLock(t)
	f.restoreDate41(t)
	f.reader.call(t, datePath41+"submit", f.input(0, "old-date"), 409)
	f.signVisit(t, f.reader, report)
	child := f.reader.call(t, datePath41+"submit", f.input(0, "fresh-date"), 200)
	f.approve(t, child)
	f.checkEntry(t, child)
}

// checkDateLock 核实锁定交集、原执行和不可变的两条事实。
func (f *dateFlow41) checkDateLock(t *testing.T) {
	t.Helper()
	e := originalExecution41(t, f.x, f.docket)
	require.Equal(t, "BLOCKED", e.State)
	require.Zero(t, e.AttemptNo)
	f.checkBlockedDetail44(t, blockedDetail44(t, f.registeredExecution, f.reader, 200), f.x.firstDay)
	check := f.db.Client.HcmPerArrivalCheck.Query().OnlyX(f.x.ctx)
	require.NotNil(t, check.InspectionID)
	require.Contains(t, string(check.Blocks), f.x.firstDay)
	require.Contains(t, string(check.Blocks), "approved-lock")
}

// restoreDate41 未解除时不得恢复，撤销锁后只回到待到岗。
func (f *dateFlow41) restoreDate41(t *testing.T) {
	t.Helper()
	q := entryAction(f.ready, "RESTORE")
	q["executionVersion"] = fmt.Sprint(originalExecution41(t, f.x, f.docket).Version)
	f.reader.call(t, approvalPath+"preview", q, 409)
	db, ctx := f.db.Client, f.x.ctx
	lock := db.HcmPerPeriodLock.Query().OnlyX(ctx)
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	require.Equal(t, "READY", approvalConfirm(t, f.reader, q)["execution"])
	require.Zero(t, originalExecution41(t, f.x, f.docket).AttemptNo)
}

// TestPER0041SubmitLockHTTP 查验后锁定，在改期送审失败的同次请求提交受阻结果。
func TestPER0041SubmitLockHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	f.signVisit(t, f.reader, f.report42(t, f.x.firstDay, "门店报到"))
	arrivalLock44(t, f.x, f.registeredExecution, f.x.firstDay)
	f.reader.call(t, datePath41+"submit", f.input(0, "late-lock"), 409)
	f.checkDateLock(t)
}

// TestPER0041PlanLockHTTP 纯计划提早受锁不得改变原执行。
func TestPER0041PlanLockHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	arrivalLock44(t, f.x, f.registeredExecution, f.x.firstDay)
	f.reader.call(t, datePath41+"submit", f.input(0, "plan-lock"), 409)
	require.Equal(t, "READY", originalExecution41(t, f.x, f.docket).State)
	require.Zero(t, f.db.Client.HcmPerArrivalCheck.Query().CountX(f.x.ctx))
}

// TestPER0041ReportedPlanLockHTTP 计划在审时已有正式报到，撤回时立即核实际日的锁。
func TestPER0041ReportedPlanLockHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	child := f.reader.call(t, datePath41+"submit", f.input(0, "plan-before-report"), 200)
	report := f.report42(t, f.x.firstDay, "门店报到")
	arrivalLock44(t, f.x, f.registeredExecution, f.x.firstDay)
	approvalConfirm(t, f.reader, approvalAction(dateDeskItem41(t, f.x, child), "WITHDRAW"))
	require.Equal(t, "BLOCKED", originalExecution41(t, f.x, f.docket).State)
	require.Nil(t, f.db.Client.HcmPerArrivalCheck.Query().OnlyX(f.x.ctx).InspectionID)
	f.restoreDate41(t)
	f.signVisit(t, f.reader, report)
	child = f.reader.call(t, datePath41+"submit", f.input(0, "fresh-after-plan"), 200)
	f.approve(t, child)
	f.checkEntry(t, child)
}
