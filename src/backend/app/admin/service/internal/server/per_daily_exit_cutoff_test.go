// 日名册按已批准的最后工作日实时截止，不能等后台停权或交接确认。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	seat "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPERDailyExitMidnight 同日入离职，未完成手工交接时跨到次日零点，不启动调度器。
func TestPERDailyExitMidnight(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: exitCatalog4})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.last = a.job.ValidFrom
	a.grant52(t, x.maker.User.UserID, "handle")
	a.grant52(t, x.account, "handle")
	a.issueWithHandover(t)
	checkDaily61(t, x, "ACTIVE", 2)
	a.pendingDailyStatus(t)
	// 只推进锁内时钟，旧工作和原编制保持开放。
	clock := formalMove7{formal0037: x, entry: a.last}
	clock.nextDayStart7(t)
	a.awaitingExit(t)
	a.checkDailyCut(t, clock.date7(1))
	// 真实停权只改变工作授权，任务前后的在册口径相同。
	a.cutByJob52(t)
	a.checkDailyCut(t, clock.date7(1))
}

// pendingDailyStatus 已批准的安排在末日仍计在职，状态、筛选与详情同时显示待离职。
func (a *formalExit52) pendingDailyStatus(t *testing.T) {
	t.Helper()
	q := object{"tab": "ACTIVE", "filters": object{"status": "待离职"}}
	p := a.reader.call(t, dailyPath61+"list", q, 200)
	for _, key := range []string{"total", "jobs", "segments"} {
		require.Equal(t, float64(1), p[key])
	}
	// 仅命中待离职员工，不能把同店其他正式员工计入。
	row := p["items"].([]any)[0].(object)
	require.Equal(t, "ST00001", row["fields"].(object)["staffNo"])
	q["key"], q["snapshot"] = row["key"], p["snapshot"]
	detail := a.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	require.Equal(t, "待离职", detail["fields"].(object)["status"])
	require.Equal(t, "待离职", detail["names"].(object)["status"])
}

// checkDailyCut 两个经办人看到同样的剩余工作，待确认也不算已办离职。
func (a *formalExit52) checkDailyCut(t *testing.T, day string) {
	t.Helper()
	for _, hr := range []*fixture{a.reader, a.checker} {
		page := hr.call(t, dailyPath61+"list", object{"tab": "ACTIVE"}, 200)
		require.Equal(t, day, page["day"])
		require.Equal(t, float64(1), page["total"])
		require.Equal(t, float64(1), page["jobs"])
		require.Equal(t, float64(1), page["segments"])
		require.Len(t, page["items"], 1)
	}
	// 全部页签同样排除待确认的工作，追溯到最后工作日仍应在册。
	a.dailyTotal(t, day, "ALL", 1)
	a.dailyTotal(t, day, "EXITED", 0)
	a.dailyTotal(t, a.last.Format(time.DateOnly), "ACTIVE", 2)
}

// issueWithHandover 保留一项未完成的交接，确保真实审批不依赖交接办结。
func (a *formalExit52) issueWithHandover(t *testing.T) {
	q := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": a.job.EmploymentNo,
		"expectedVersion": fmt.Sprint(a.job.Version), "lastDay": a.last.Format(time.DateOnly), "reason": "CONTRACT_END", "explanation": "合成离职"}
	q["handovers"] = []object{{"title": "交还钥匙", "owner": "m2", "completed": false, "note": "合成交接说明"}}
	draft := a.reader.call(t, issuePath50, q, 200)
	a.approved52(t, approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT")))
}

// awaitingExit 最后工作日后待确认，不提前释放原编制或转入已离职。
func (a *formalExit52) awaitingExit(t *testing.T) {
	row := pageList1(t, a.reader, "exits", object{"tab": "待离职"})
	require.Equal(t, "已过最后工作日，待确认", row["situation"])
	db := a.db.Client
	require.Nil(t, db.HcmPerExitCurrent.Query().OnlyX(a.ctx).CutAt)
	require.Nil(t, db.HcmPerEmployment.GetX(a.ctx, a.job.ID).ValidUntil)
	held := db.HcmPerSeat.Query().Where(seat.RevisionID(a.job.RevisionID)).OnlyX(a.ctx)
	require.Equal(t, "USED", held.State)
	require.Nil(t, held.ValidUntil)
}

// dailyTotal 通过日名册按指定日期同时检查人数和实际行。
func (a *formalExit52) dailyTotal(t *testing.T, day, tab string, count int) {
	t.Helper()
	page := a.reader.call(t, dailyPath61+"list", object{"day": day, "tab": tab}, 200)
	require.Equal(t, float64(count), page["total"])
	require.Equal(t, count, sizeOf(page["items"]))
}

// TestPERDailyExitPendingChange 跨日任职在改期、取消未批准时都沿用原截止。
func TestPERDailyExitPendingChange(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: exitCatalog4})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.grant52(t, x.maker.User.UserID, "handle")
	a.grant52(t, x.maker.User.UserID, "exit_withdraw")
	a.issue52(t)
	next := a.last.AddDate(0, 0, 1).Format(time.DateOnly)
	q := entryAction(a.ready, "RESCHEDULE_EXIT")
	q["exitChange"], q["reason"] = object{"lastDay": next}, "调整最后工作日"
	sent := approvalConfirm(t, a.reader, q)
	a.dailyTotal(t, next, "ACTIVE", 1)
	// 撤回改期再申请取消，期间都不能延长原来的在册日期。
	approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	q = entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "继续在岗"
	approvalConfirm(t, a.reader, q)
	a.choose0037(t, next)
	a.dailyTotal(t, next, "ACTIVE", 1)
	a.dailyTotal(t, a.last.Format(time.DateOnly), "ACTIVE", 2)
}

// TestPERDailyExitPosts 兼岗派往二店支援，原定任职晚于离职，三个任职段须同时停止展示。
func TestPERDailyExitPosts(t *testing.T) {
	ext := func(rows []object) []object { return exitCatalog4(moveCatalog7(rows)) }
	m := beginMoveWithCatalog45(t, formalApplicant0037{Name: "合成跨店离职"}, ext)
	a := m.prepareExit52(t, m.job)
	part, support := m.partSupportSetup45(t)
	m.grant7(t, m.reader, "handle", "a")
	m.grant7(t, m.reader, "handle", "b")
	// 有跨店支援的离职还需接收店的独立经办和审批资格。
	m.grant7(t, m.reader, "exit", "b")
	m.grant7(t, m.checker, "exit_approve", "b")
	a.job = m.db.Client.HcmPerEmployment.GetX(m.ctx, m.job.ID)
	a.issue52(t)
	// 过零点后无权沿用前一日在职详情的快照，两店的任职均从日名册消失。
	q := m.lastDayDetail(t)
	m.advance7(t, 2)
	m.reader.call(t, dailyPath61+"detail", q, 409)
	page := m.reader.call(t, dailyPath61+"list", object{"tab": "ACTIVE", "search": "合成跨店离职"}, 200)
	require.Equal(t, float64(0), page["total"])
	require.Empty(t, page["items"])
	require.Equal(t, "USED", m.partSeat45(t, part).State)
	require.Equal(t, m.date7(8), m.db.Client.HcmPerSegment.GetX(m.ctx, support.ID).ValidUntil.Format(time.DateOnly))
}

// lastDayDetail 最后工作日仍然按人合并，详情包含每段已授权的任职。
func (m *formalMove7) lastDayDetail(t *testing.T) object {
	t.Helper()
	q := object{"tab": "ACTIVE", "search": "合成跨店离职"}
	page := m.reader.call(t, dailyPath61+"list", q, 200)
	require.Equal(t, m.date7(1), page["day"])
	require.Equal(t, float64(1), page["total"])
	require.Equal(t, float64(3), page["segments"])
	q["snapshot"], q["key"] = page["snapshot"], page["items"].([]any)[0].(object)["key"]
	row := m.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	require.Len(t, row["posts"], 3)
	return q
}
