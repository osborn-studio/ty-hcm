// 同一张批准入职单的连续改期、竞争与独立回读。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"testing"
	"time"
)

const datePath41 = "enterprise-personnel-reschedule/"

// dateFlow41 从批准入职的真实回执继续操作原单。
type dateFlow41 struct {
	*registeredExecution             // 报到、亲验与执行入口
	x                    *formal0037 // 隔离账套
	today                time.Time   // 账套业务日
}

// beginDate41 原计划在今天之后，允许按受控日历先改两次。
func beginDate41(t *testing.T, offset int) *dateFlow41 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: dateCatalog41})
	today, err := time.Parse(time.DateOnly, x.firstDay)
	require.NoError(t, err)
	x.prepareApplicant0037(t, formalApplicant0037{Entry: today.AddDate(0, 0, offset).Format(time.DateOnly)})
	d := x.register0037(t)
	v, ready := x.approve0037(t, d)
	row := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: row, before: x.db.Client.HcmRevision.GetX(x.ctx, row.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: ready}
	a.enableArrival42(t)
	return &dateFlow41{a, x, today}
}

// input 构造按原批准修订受理的日期请求。
func (f *dateFlow41) input(offset int, key string) object {
	return object{"caseId": fmt.Sprint(f.docket.CaseID), "revisionId": fmt.Sprint(f.before.ID), "day": f.today.AddDate(0, 0, offset).Format(time.DateOnly), "requestId": key, "reason": "门店确认入职日期"}
}

// approve 独立审批人从实际待办取得本次子单。
func (f *dateFlow41) approve(t *testing.T, out object) object {
	t.Helper()
	return approvalConfirm(t, f.checker, approvalAction(dateDeskItem41(t, f.x, out), "APPROVE"))
}

// read 只按原单与本人请求号回读。
func (f *dateFlow41) read(t *testing.T, q object) object {
	t.Helper()
	return f.reader.call(t, datePath41+"read", object{"caseId": q["caseId"], "requestId": q["requestId"]}, 200)
}

// TestPER0041ConsecutiveHTTP 两次提前不得重占，重放第一笔只回第一笔。
func TestPER0041ConsecutiveHTTP(t *testing.T) {
	f := beginDate41(t, 2)
	first, second := f.input(1, "date-first"), f.input(0, "date-second")
	a := f.reader.call(t, datePath41+"submit", first, 200)
	f.approve(t, a)
	b := f.reader.call(t, datePath41+"submit", second, 200)
	require.NotEqual(t, a["caseId"], b["caseId"])
	again := f.reader.call(t, datePath41+"submit", first, 200)
	require.Equal(t, a["caseId"], again["caseId"])
	f.approve(t, b)
	// 历史回执与最新指令不可混淆。
	require.Equal(t, "2", f.read(t, first)["generation"])
	require.Equal(t, "3", f.read(t, second)["generation"])
	f.checkDates(t, a, b)
}

// checkDates 预留按三个不重叠的半开区间衔接，号额只有原单一份。
func (f *dateFlow41) checkDates(t *testing.T, a, b object) {
	t.Helper()
	db, ctx := f.x.db.Client, f.x.ctx
	ids := []int64{f.before.ID, childRevision41(t, f.x, a), childRevision41(t, f.x, b)}
	seats := db.HcmPerSeat.Query().Where(s.RevisionIDIn(ids...), s.State("HELD")).Order(ent.Asc(s.FieldValidFrom)).AllX(ctx)
	require.Len(t, seats, 3)
	for i, row := range seats {
		require.True(t, row.ValidFrom.Equal(f.today.AddDate(0, 0, i)))
		if i < 2 {
			require.NotNil(t, row.ValidUntil)
			require.True(t, row.ValidUntil.Equal(seats[i+1].ValidFrom))
		}
	}
	require.Equal(t, f.before.ID, db.HcmPerNumberHold.Query().Where(n.RevisionIDIn(ids...)).OnlyX(ctx).RevisionID)
	require.Equal(t, f.before.Payload, db.HcmRevision.GetX(ctx, f.before.ID).Payload)
}

// dateCatalog41 到岗改期动作与到岗派发、原单送审分别授权。
func dateCatalog41(rows []object) []object {
	fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read", "write"}}
	profile := object{"flow": "submit", "node": "arrival", "states": []string{"ARRIVAL"}, "fields": fields}
	return append(rows, object{"id": "per.arrival", "resource": "personnel", "action": "arrival", "name": "到岗改期", "objects": rows[0]["objects"], "profile": profile})
}

// TestPER0041PlanRaceHTTP 两笔新请求竞争只立一单，重放不增单，在审不准用到岗替换计划。
func TestPER0041PlanRaceHTTP(t *testing.T) {
	f := beginDate41(t, 2)
	q := f.input(0, "date-race-a")
	other := f.input(1, "date-race-b")
	codes := f.compete(t, q, datePath41+"submit", other)
	require.ElementsMatch(t, []int{200, 409}, codes)
	if codes[1] == 200 {
		q = other
	}
	require.Equal(t, []int{200, 200}, f.compete(t, q, datePath41+"submit", q))
	out := f.read(t, q)
	require.Equal(t, "PENDING", out["state"])
	// 登记来店事实不能冒用在审计划直接办理。
	report := f.report42(t, f.x.firstDay, "到店登记")
	f.inspect42(t, report["arrivalId"].(string), 409)
	item := dateDeskItem41(t, f.x, out)
	f.checker.call(t, approvalPath+"preview", approvalAction(item, "APPROVE"), 409)
	approvalConfirm(t, f.reader, approvalAction(item, "WITHDRAW"))
	f.inspect42(t, report["arrivalId"].(string), 200)
}

// compete 两个 HTTP 写请求同时放行，限流后只用同号重试。
func (f *dateFlow41) compete(t *testing.T, q object, path string, other object) []int {
	t.Helper()
	start := make(chan struct{})
	results := make(chan int, 1)
	go func() { <-start; results <- f.postDate(t, datePath41+"submit", q) }()
	close(start)
	code := f.postDate(t, path, other)
	return []int{<-results, code}
}

// postDate 并发容量限制（429）不视作业务冲突，服务故障不重试。
func (f *dateFlow41) postDate(t *testing.T, path string, q object) int {
	for i := 0; i < 20; i++ {
		if code := personnelHTTPCode(t, f.reader, path, q); code != 429 {
			return code
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 429
}

// TestPER0041CloseRaceHTTP 预览后改期与未入职终止竞争，后者必须在锁内重新判断。
func TestPER0041CloseRaceHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	reasonVault0016(t, f.reader)
	stop := cancel0017(f.ready, "NO_SHOW")
	stop["reason"] = "已向本人及门店核实确实未到"
	stop["proof"] = f.reader.call(t, approvalPath+"preview", stop, 200)["proof"]
	stop["requestId"] = "date-race-close"
	codes := f.compete(t, f.input(0, "date-race-submit"), approvalPath+"change", stop)
	require.ElementsMatch(t, []int{200, 409}, codes)
	root := f.x.db.Client.HcmPerDocket.GetX(f.x.ctx, f.docket.ID)
	require.Equal(t, codes[0] == 200, root.Stage == "DATE_APPROVING")
	require.Equal(t, codes[1] == 200, root.Stage == "CANCELLED")
}
