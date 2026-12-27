// 受理快照不得随后续的审批、改期及退撤改变。
package server_test

import (
	"reflect"
	"testing"
)

// TestPER0054Replay 原号回查只显示当时的修订和受理状态。
func TestPER0054Replay(t *testing.T) {
	a := verified0054(t)
	for _, action := range []string{"RETURN", "WITHDRAW", "APPROVE"} {
		t.Run(action, func(t *testing.T) {
			q := entryAction(a.ready, "EXIT_REPLACE")
			sent := approvalConfirm(t, a.officer, q)
			f, op := a.checker, approvalAction(sent, action)
			if action == "RETURN" {
				op["reason"] = "重新核实"
			}
			if action == "WITHDRAW" {
				f = a.officer
			}
			approvalConfirm(t, f, op)
			// 后续业务不能改变当时的受理回执。
			replay := a.officer.call(t, approvalPath+"change", q, 200)
			if !reflect.DeepEqual(sent, replay) {
				t.Fatal("重放修订或状态改变", sent["revisionId"], replay["revisionId"], sent["state"], replay["state"])
			}
		})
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
