// 已报到只能由亲验者申请实际日期，自动续办与改期有独立结果。
package server_test

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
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
	// 改期和原单预留共用转实段。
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
	require.Equal(t, "BLOCKED", originalExecution41(t, f.x, f.docket).State)
	f.signVisit(t, f.reader, report)
	f.reader.call(t, datePath41+"submit", f.input(0, "locked-visit"), 409)
	require.Equal(t, f.before.ID, f.x.db.Client.HcmPerSeat.Query().Where(s.State("HELD")).OnlyX(f.x.ctx).RevisionID)
}

// TestPER0041UnknownHTTP 模拟原单投递事务丢失，批准重放不能重新派发。
func TestPER0041UnknownHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	f.signVisit(t, f.reader, f.report42(t, f.x.firstDay, "到岗登记"))
	q := f.input(0, "date-unknown")
	child := f.reader.call(t, datePath41+"submit", q, 200)
	approve := approvalAction(dateDeskItem41(t, f.x, child), "APPROVE")
	db := f.x.db.Client
	before := db.HcmPerEmployment.Query().CountX(f.x.ctx)
	db.HcmPerEmployment.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			return nil, fmt.Errorf("合成入职事务中断")
		})
	})
	// 只回读新日回执，原单保留一次待核尝试。
	approvalConfirm(t, f.checker, approve)
	f.checker.call(t, approvalPath+"change", approve, 200)
	require.Equal(t, "APPLIED", f.read(t, q)["state"])
	f.checkUnknown(t, db, before)
}

// checkUnknown 核对原单未重发，也没有写入目标任职。
func (f *dateFlow41) checkUnknown(t *testing.T, db *ent.Client, before int) {
	t.Helper()
	exec := originalExecution41(t, f.x, f.docket)
	require.Equal(t, "CHECKING", exec.State)
	require.EqualValues(t, 1, exec.AttemptNo)
	require.Equal(t, before, db.HcmPerEmployment.Query().CountX(f.x.ctx))
	require.Zero(t, db.HcmPerEmployment.Query().Where(j.RevisionID(f.before.ID)).CountX(f.x.ctx))
}

// TestPER0041TerminateRaceHTTP 受阻后独立终止与改期竞争，不能同时建立两份结果。
func TestPER0041TerminateRaceHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, f.account, "terminate")
	reasonVault0016(t, f.checker)
	f.officer = f.approvalAgent(t, "execute", "entry", "arrival")
	pv := f.input(0, "date-end-preview")
	delete(pv, "reason")
	require.Equal(t, "PLAN", f.officer.call(t, datePath41+"preview", pv, 200)["action"])
	f.closeBinding16(t)
	b := approvalConfirm(t, f.officer, entryAction(f.ready, "BLOCK"))
	q := endRequest(b)
	q["reason"] = "确认未到且原经办绑定永久结束"
	q["proof"], q["requestId"] = f.checker.call(t, approvalPath+"preview", q, 200)["proof"], "date-terminate"
	// 不共用登录账号。
	require.Equal(t, "DENY", f.officer.call(t, datePath41+"preview", pv, 200)["action"])
	f.raceEnd(t, q)
}

// raceEnd 旧页提交时原单已受阻，只能独立终止。
func (f *dateFlow41) raceEnd(t *testing.T, q object) {
	t.Helper()
	start := make(chan struct{})
	result := make(chan int, 1)
	go func() {
		<-start
		result <- personnelHTTPCode(t, f.officer, datePath41+"submit", f.input(0, "retry-date"))
	}()
	close(start)
	code := personnelHTTPCode(t, f.checker, approvalPath+"change", q)
	require.Equal(t, []int{200, 409}, []int{code, <-result})
	require.Equal(t, code == 200, f.x.db.Client.HcmPerDocket.GetX(f.x.ctx, f.docket.ID).Stage == "CANCELLED")
}

// TestPER0041HeldReviewHTTP 在审时额度依据失效，旧同意页不能继续，但撤回可正常释放。
func TestPER0041HeldReviewHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	out := f.reader.call(t, datePath41+"submit", f.input(0, "date-quota"), 200)
	item := dateDeskItem41(t, f.x, out)
	q := approvalAction(item, "APPROVE")
	q["proof"], q["requestId"] = f.checker.call(t, approvalPath+"preview", q, 200)["proof"], "date-review-quota"
	// 仅在本例读取编制时模拟依据已不再可用，保留原数据库行。
	f.x.db.Client.HcmPerCapacity.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, query ent.Query) (ent.Value, error) {
			if _, ok := query.(*ent.HcmPerCapacityQuery); ok {
				return []*ent.HcmPerCapacity{}, nil
			}
			return next.Query(ctx, query)
		})
	}))
	f.checker.call(t, approvalPath+"change", q, 409)
	approvalConfirm(t, f.reader, approvalAction(item, "WITHDRAW"))
	require.Equal(t, f.before.ID, f.x.db.Client.HcmPerSeat.Query().Where(s.State("HELD")).OnlyX(f.x.ctx).RevisionID)
}
