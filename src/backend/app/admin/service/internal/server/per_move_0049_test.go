// 用实际终审指令验证异动先执行、后取消和同版并发。
package server_test

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0049DispatchFirst 先执行则原待核取消作废，不能再退额。
func TestPER0049DispatchFirst(t *testing.T) {
	a := move0017(t)
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	stale := pendingAction(t, a.officer, cancel0017(waiting, "CONFIRM_CANCEL"))
	out := approvalConfirm(t, a.officer, entryAction(waiting, "DISPATCH"))
	if out["execution"] != "APPLIED" {
		t.Fatal("异动未执行", out["execution"])
	}
	// 确认前旧签名仍须按同一指令重查。
	a.officer.call(t, approvalPath+"change", stale, 409)
	a.result0049(t)
}

// TestPER0049RaceCancel 同一有效经办账号分两次 HTTP 请求争同一批准，最多一次取得执行权。
func TestPER0049RaceCancel(t *testing.T) {
	a := move0017(t)
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	closeRequest := pendingAction(t, a.officer, cancel0017(waiting, "CONFIRM_CANCEL"))
	dispatch := pendingAction(t, a.officer, entryAction(waiting, "DISPATCH"))
	// 复用同一账号的两条回环连接，确保确实在有效授权下竞争。
	race := approvalEnv{matchEnv: &matchEnv{reader: a.officer}}
	got := race.raceEntries([]object{closeRequest, dispatch})
	if !slices.Equal(got, []int{200, 409}) {
		t.Fatal("取消与执行并发返回", got)
	}
	a.result0049(t)
}

// result0049 生效必须同时作废取消，取消成功不能另有生效事实。
func (a *closing0017) result0049(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	if e.State == "TERMINATED" {
		a.closed(t)
		return
	}
	if e.State != "APPLIED" || e.ReceiptKey == nil || db.HcmPerDecision.Query().OnlyX(ctx).State != "INVALID" {
		t.Fatal("异动执行后未废取消", e.State)
	}
}
