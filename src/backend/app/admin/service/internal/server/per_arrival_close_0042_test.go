// 报到与终止、重开同时提交时只成一笔，败方回滚且不留下占用、工号或入口残余。
package server_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	entry "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	seat "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// arrivalRaceCall43 记录并发送一次真实管理端请求。
type arrivalRaceCall43 struct {
	token string // 请求身份令牌
	path  string // 管理端接口路径
	body  object // 请求体
}

// arrivalRaceResult43 记录并发请求的最终状态码和响应。
type arrivalRaceResult43 struct {
	call  arrivalRaceCall43 // 对应请求
	code  int               // 最终状态码
	reply object            // 响应体
}

// arrivalRaceSetup43 保存并发前的报到请求与本人入口状态。
type arrivalRaceSetup43 struct {
	report object // 报到请求体
	other  object // 终止请求体
	access string // 并发前本人入口状态
}

// reopenRace43 保存重开并发前后的原单、请求与结果。
type reopenRace43 struct {
	report object              // 报到请求体
	old    *ent.HcmPerDocket   // 已结束原单
	win    arrivalRaceResult43 // 重开胜方
	lose   arrivalRaceResult43 // 报到败方
}

// TestPER0042ArrivalTerminateRace 报到与未到终止并发只成一笔，败方不留事实、席位、工号或入口残余。
func TestPER0042ArrivalTerminateRace(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	// 两份请求都按并发前的受理版构造并取得各自的真实依据。
	report := a.reportBody42(day, "91")
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "已与本人核实确未到岗"
	terminate := pendingAction(t, a.officer, q)
	setup := arrivalRaceSetup43{report: report, other: terminate}
	setup.access = a.entryState43(x)
	srv := httptest.NewServer(x.http)
	defer srv.Close()
	// 同一会话并发提交，服务端事务只可有一笔成功。
	got := raceArrival43(srv, [2]arrivalRaceCall43{
		{token: a.officer.token, path: arrivalPath42 + "report", body: report},
		{token: a.officer.token, path: approvalPath + "change", body: terminate},
	})
	a.checkTerminateOrReport43(t, x, setup, got)
}

// TestPER0042ArrivalReopenRace 报到与重开并发只成一笔，败方不留到岗事实、席位、工号或入口残余。
func TestPER0042ArrivalReopenRace(t *testing.T) {
	x, a := approved0043(t)
	old := a.noShow43(t, x)
	other := x.approvalAgent(t, "entry", "verify")
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.reportBody42(day, "92")
	reopen := reissueRequest43(old)
	srv := httptest.NewServer(x.http)
	defer srv.Close()
	// 已结束原单上同时提交迟到报到与唯一重开。
	got := raceArrival43(srv, [2]arrivalRaceCall43{
		{token: a.officer.token, path: arrivalPath42 + "report", body: report},
		{token: other.token, path: reissuePath43, body: reopen},
	})
	win, lose := raceOutcome43(t, got)
	require.Equal(t, reissuePath43, win.call.path)
	require.Equal(t, arrivalPath42+"report", lose.call.path)
	x.checkReopenRace43(t, a, reopenRace43{report: report, old: old, win: win, lose: lose})
}

// entryState43 回读原单当前唯一有效本人入口状态。
func (a *registeredExecution) entryState43(x *formal0037) string {
	return x.db.Client.HcmPerEntryAccess.Query().Where(entry.CaseID(a.docket.CaseID), entry.StateNEQ("INVALID")).OnlyX(x.ctx).State
}

// noShow43 由一名本店有到岗权人员确认确未到，并返回结束版原单。
func (a *registeredExecution) noShow43(t *testing.T, x *formal0037) *ent.HcmPerDocket {
	t.Helper()
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "已向本人和本店核实确未到岗"
	require.Equal(t, "TERMINATED", approvalConfirm(t, a.officer, q)["execution"])
	a.officer.call(t, approvalPath+"change", q, 200)
	return x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID)
}

// raceArrival43 并发提交两笔请求，受理限额忙等后返回各自最终结果。
func raceArrival43(srv *httptest.Server, calls [2]arrivalRaceCall43) [2]arrivalRaceResult43 {
	start := make(chan struct{})
	out := make(chan arrivalRaceResult43, 2)
	for _, call := range calls {
		// 两笔等待同一开始信号，尽量同时进入服务端事务。
		go func(c arrivalRaceCall43) {
			<-start
			out <- postArrivalRetry43(srv, c)
		}(call)
	}
	close(start)
	return [2]arrivalRaceResult43{<-out, <-out}
}

// postArrivalRetry43 只对并发受理限额（429）重试，保留同一请求体与请求号，服务故障不重试。
func postArrivalRetry43(srv *httptest.Server, c arrivalRaceCall43) arrivalRaceResult43 {
	r := arrivalRaceResult43{call: c}
	for retry := 0; retry < 20; retry++ {
		r.code, r.reply = personnelPost(srv, c.token, c.path, c.body)
		if r.code != 429 {
			return r
		}
		time.Sleep(50 * time.Millisecond)
	}
	return r
}

// raceOutcome43 只接受一次成功和一次明确业务冲突，返回胜方与败方。
func raceOutcome43(t *testing.T, got [2]arrivalRaceResult43) (arrivalRaceResult43, arrivalRaceResult43) {
	t.Helper()
	win, lose := got[0], got[1]
	if lose.code == 200 {
		win, lose = lose, win
	}
	if win.code != 200 || lose.code != 409 || lose.reply["reason"] != "PER_CONFLICT" {
		t.Fatalf("并发提交应为一次成功和一次冲突，实际 %d、%d，原因 %v", win.code, lose.code, lose.reply["reason"])
	}
	return win, lose
}

// checkTerminateOrReport43 按胜方核对唯一生效的办理和败方完整回滚。
func (a *registeredExecution) checkTerminateOrReport43(t *testing.T, x *formal0037, s arrivalRaceSetup43, got [2]arrivalRaceResult43) {
	t.Helper()
	win, lose := raceOutcome43(t, got)
	if win.call.path == arrivalPath42+"report" {
		// 报到胜出时，终止请求不得写入决定或释放原占用。
		a.assertReportWinner43(t, x, s, lose)
		return
	}
	// 终止胜出时，报到请求不得写入事实、跟进或请求命令。
	a.assertTerminateWinner43(t, x, s, lose)
}

// assertReportWinner43 核对报到胜出后的单份事实和原席位、号额、入口占用。
func (a *registeredExecution) assertReportWinner43(t *testing.T, x *formal0037, s arrivalRaceSetup43, lose arrivalRaceResult43) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, "PER_CONFLICT", lose.reply["reason"])
	require.Zero(t, db.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.before.ID)).CountX(ctx))
	require.False(t, db.HcmCommand.Query().Where(hcmcommand.RequestKey(s.other["requestId"].(string))).ExistX(ctx))
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("REPORT")).CountX(ctx))
	require.Zero(t, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("NO_SHOW")).CountX(ctx))
	require.Equal(t, 1, db.HcmPerFollowup.Query().Where(hcmperfollowup.CaseID(a.docket.CaseID)).CountX(ctx))
	require.Equal(t, "HELD", db.HcmPerSeat.Query().Where(seat.RevisionID(a.before.ID)).OnlyX(ctx).State)
	require.Equal(t, "RESERVED", db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(a.before.ID)).OnlyX(ctx).State)
	require.Equal(t, s.access, a.entryState43(x))
}

// assertTerminateWinner43 核对终止胜出后的清理与未落地的败方报到。
func (a *registeredExecution) assertTerminateWinner43(t *testing.T, x *formal0037, s arrivalRaceSetup43, lose arrivalRaceResult43) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, "PER_CONFLICT", lose.reply["reason"])
	require.Zero(t, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.KindIn("REPORT", "MESSAGE")).CountX(ctx))
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("NO_SHOW")).CountX(ctx))
	require.Zero(t, db.HcmPerFollowup.Query().Where(hcmperfollowup.CaseID(a.docket.CaseID)).CountX(ctx))
	require.False(t, db.HcmCommand.Query().Where(hcmcommand.RequestKey(s.report["requestId"].(string))).ExistX(ctx))
	require.Equal(t, "CANCELLED", db.HcmPerDocket.GetX(ctx, a.docket.ID).Stage)
	require.Equal(t, "RELEASED", db.HcmPerSeat.Query().Where(seat.RevisionID(a.before.ID)).OnlyX(ctx).State)
	require.Equal(t, "RETURNED", db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(a.before.ID)).OnlyX(ctx).State)
	require.Equal(t, "CANCELLED", a.entryState43(x))
}

// checkReopenRace43 核对重开胜出后败方无到岗事实，旧单释放而新单不提前占席占号。
func (x *formal0037) checkReopenRace43(t *testing.T, a *registeredExecution, s reopenRace43) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, "PER_CONFLICT", s.lose.reply["reason"])
	next := db.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(s.old.CaseID)).OnlyX(ctx)
	x.verifyReissue43(t, s.old, s.win.reply)
	// 败方报到与重开不留到岗事实、当日跟进或请求命令。
	require.Zero(t, db.HcmPerArrival.Query().Where(hcmperarrival.CaseIDIn(s.old.CaseID, next.CaseID), hcmperarrival.KindIn("REPORT", "MESSAGE")).CountX(ctx))
	require.Zero(t, db.HcmPerFollowup.Query().Where(hcmperfollowup.CaseIDIn(s.old.CaseID, next.CaseID)).CountX(ctx))
	require.False(t, db.HcmCommand.Query().Where(hcmcommand.RequestKey(s.report["requestId"].(string))).ExistX(ctx))
	// 旧单保持退席退号，新单未送审前不得出现席位或工号预占。
	require.Equal(t, "RELEASED", db.HcmPerSeat.Query().Where(seat.RevisionID(s.old.RevisionID)).OnlyX(ctx).State)
	require.Equal(t, "RETURNED", db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(s.old.RevisionID)).OnlyX(ctx).State)
	require.Zero(t, db.HcmPerSeat.Query().Where(seat.RevisionID(next.RevisionID)).CountX(ctx))
	require.Zero(t, db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(next.RevisionID)).CountX(ctx))
}
