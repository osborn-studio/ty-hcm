// 已报到只能由亲验者申请实际日期，自动续办与改期有独立结果。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPER0041ActualHTTP 已报到的在办事项，核验经办不能冒充本次亲验者。
func TestPER0041ActualHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	report := f.report42(t, f.x.firstDay, "门店到店记录")
	q := f.input(0, "date-actual")
	f.reader.call(t, datePath41+"submit", q, 409)
	// 实际查验人只有到岗权，没有入职送审权。
	inspector := f.approvalAgent(t, "arrival", "execute", "withdraw")
	f.signVisit(t, inspector, report)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	f.reader.call(t, datePath41+"submit", q, 409)
	inspector.call(t, datePath41+"submit", f.input(-1, "date-forged"), 409)
	child := inspector.call(t, datePath41+"submit", q, 200)
	f.reader.call(t, approvalPath+"preview", approvalAction(dateDeskItem41(t, f.x, child), "WITHDRAW"), 403)
	f.approve(t, child)
	f.checkEntry(t, child)
	got := inspector.call(t, datePath41+"read", object{"caseId": q["caseId"], "requestId": q["requestId"]}, 200)
	require.Equal(t, "APPLIED", got["state"])
	require.Equal(t, child["caseId"], inspector.call(t, datePath41+"submit", q, 200)["caseId"])
}

// signVisit 使用指定登录人完成正式查验。
func (f *dateFlow41) signVisit(t *testing.T, who *fixture, report object) {
	t.Helper()
	who.call(t, arrivalPath42+"inspect", object{"caseId": fmt.Sprint(f.docket.CaseID), "arrivalId": report["arrivalId"],
		"expectedVersion": fmt.Sprint(f.currentVersion42(t)), "personSeen": true, "originalSeen": true, "match": true, "requestId": fmt.Sprintf("visit-%d", f.currentVersion42(t))}, 200)
}

// checkEntry 改期执行和原单入职分别成功，两段编制与工号只核销一次。
func (f *dateFlow41) checkEntry(t *testing.T, child object) {
	t.Helper()
	db, ctx := f.x.db.Client, f.x.ctx
	exec := originalExecution41(t, f.x, f.docket)
	require.Equal(t, "APPLIED", exec.State)
	require.EqualValues(t, 1, exec.AttemptNo)
	emp := db.HcmPerEmployment.Query().Where(j.RevisionID(f.before.ID)).OnlyX(ctx)
	require.Equal(t, f.x.firstDay, emp.ValidFrom.Format(time.DateOnly))
	seats := db.HcmPerSeat.Query().Where(s.RevisionIDIn(f.before.ID, childRevision41(t, f.x, child))).AllX(ctx)
	require.Len(t, seats, 2)
	for _, row := range seats {
		require.Equal(t, "USED", row.State)
		require.NotNil(t, row.SegmentID)
	}
	require.Equal(t, *seats[0].SegmentID, *seats[1].SegmentID)
	require.Equal(t, "USED", db.HcmPerNumberHold.Query().OnlyX(ctx).State)
	require.Equal(t, f.before.Payload, db.HcmRevision.GetX(ctx, f.before.ID).Payload)
}

// TestPER0041DispatchRaceHTTP 同日到岗确认与改计划并发，已有亲验只办入职。
func TestPER0041DispatchRaceHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	q := f.input(0, "date-plan")
	out := f.reader.call(t, datePath41+"submit", q, 200)
	f.approve(t, out)
	report := f.report42(t, f.x.firstDay, "门店确认已来")
	f.signVisit(t, f.reader, report)
	dispatch := entryAction(f.ready, "DISPATCH")
	dispatch["proof"] = f.reader.call(t, approvalPath+"preview", dispatch, 200)["proof"]
	dispatch["requestId"] = "date-confirm"
	require.Equal(t, []int{409, 200}, f.compete(t, f.input(1, "date-other"), approvalPath+"change", dispatch))
	f.checkEntry(t, out)
}

// TestPER0041ActualReturnHTTP 撤回后须重验，新锁阻止批准及再次占位。
func TestPER0041ActualReturnHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	report := f.report42(t, f.x.firstDay, "门店报到")
	f.signVisit(t, f.reader, report)
	child := f.reader.call(t, datePath41+"submit", f.input(0, "actual-withdraw"), 200)
	approvalConfirm(t, f.reader, approvalAction(dateDeskItem41(t, f.x, child), "WITHDRAW"))
	f.reader.call(t, datePath41+"submit", f.input(0, "stale-visit"), 409)
	f.signVisit(t, f.reader, report)
	// 审批中锁定实际日，仍可退回。
	next := f.reader.call(t, datePath41+"submit", f.input(0, "actual-return"), 200)
	item := dateDeskItem41(t, f.x, next)
	arrivalLock44(t, f.x, f.registeredExecution, f.x.firstDay)
	f.checker.call(t, approvalPath+"preview", approvalAction(item, "APPROVE"), 409)
	q := approvalAction(item, "RETURN")
	q["reason"] = "实际日已锁定"
	approvalConfirm(t, f.checker, q)
	f.signVisit(t, f.reader, report)
	f.reader.call(t, datePath41+"submit", f.input(0, "locked-visit"), 409)
	require.Equal(t, f.before.ID, f.x.db.Client.HcmPerSeat.Query().Where(s.State("HELD")).OnlyX(f.x.ctx).RevisionID)
}
