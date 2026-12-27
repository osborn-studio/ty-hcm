// 受理快照不得随后续的审批、改期及退撤改变。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"reflect"
	"testing"
	"time"
)

// TestPER0054Replay 原号回查只显示当时的修订和受理状态。
func TestPER0054Replay(t *testing.T) {
	a := verified0054(t)
	var snapshots [][2]object
	for _, action := range []string{"RETURN", "WITHDRAW", "WITHDRAW", "APPROVE"} {
		t.Run(action, func(t *testing.T) {
			q := entryAction(a.ready, "EXIT_REPLACE")
			sent := approvalConfirm(t, a.officer, q)
			snapshots = append(snapshots, [2]object{q, sent})
			// 实际办理完毕后再比较完整快照。
			a.changeAfterSend0054(t, sent, action)
			// 后续业务不能改变当时的受理回执。
			replay := a.officer.call(t, approvalPath+"change", q, 200)
			if !reflect.DeepEqual(sent, replay) {
				t.Fatal("重放修订或状态改变", sent["revisionId"], replay["revisionId"], sent["state"], replay["state"])
			}
		})
	}
	a.repeatNextDay0054(t, snapshots)
}

// repeatNextDay0054 账套次日按原受理重放全部退回、两次撤回和批准，不产生新修订。
func (a *closing0017) repeatNextDay0054(t *testing.T, saved [][2]object) {
	t.Helper()
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	now := time.Now().In(loc)
	next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 1, 0, 0, loc)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := db.HcmRevision.Query().CountX(ctx)
	// 仅推进锁内时钟，不直接改动原单或命令。
	db.HcmTenantGuard.Intercept(exitClock51(next))
	for _, pair := range saved {
		if !reflect.DeepEqual(pair[1], a.officer.call(t, approvalPath+"change", pair[0], 200)) {
			t.Fatal("次日回查改写了受理快照")
		}
	}
	if db.HcmRevision.Query().CountX(ctx) != before {
		t.Fatal("跨日重放新增修订")
	}
}

// TestPER0054DateReplay 改期后的核实重放须保持新日期。
func TestPER0054DateReplay(t *testing.T) {
	a := futureReplacement0054(t)
	a.approve52(t, approvalConfirm(t, a.officer, a.change52("RESCHEDULE_EXIT")))
	extendExitScope0054(t, a)
	q := entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT")
	out := approvalConfirm(t, a.checker, q)
	if !reflect.DeepEqual(out, a.checker.call(t, approvalPath+"change", q, 200)) {
		t.Fatal("核实重放未保留新日期")
	}
}

// changeAfterSend0054 退回、撤回和批准分别由实际办理人完成。
func (a *closing0017) changeAfterSend0054(t *testing.T, sent object, action string) {
	t.Helper()
	f, op := a.checker, approvalAction(sent, action)
	if action == "RETURN" {
		op["reason"] = "重新核实"
	}
	if action == "WITHDRAW" {
		f = a.officer
	}
	approvalConfirm(t, f, op)
}
