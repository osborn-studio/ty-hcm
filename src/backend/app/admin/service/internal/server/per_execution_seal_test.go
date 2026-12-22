// 有过投递尝试的终止必须覆盖整个原指令。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// sealPending 先核清尝试未生效，保持占用，再独立登记封止意图。
func sealPending(t *testing.T) (*approvalEnv, *fixture, *executionProbe, object) {
	t.Helper()
	a, f, p := executionActors(t)
	out := executionReady(t, a)
	p.outcome = "NOT_APPLIED"
	blocked := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if blocked["execution"] != "BLOCKED" {
		t.Fatal("未核清本次尝试")
	}
	p.facts.Arrived, p.facts.Permanent = false, true
	waiting := approvalConfirm(t, f, endRequest(blocked))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 仅登记封止，不以尝试级证明提前释放。
	if db.HcmExecution.Query().OnlyX(ctx).TerminateCommandID == nil || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("提前释放")
	}
	f.call(t, approvalPath+"preview", entryAction(waiting, "RESTORE"), 409)
	return a, f, p, waiting
}

// TestPERExecutionSeal 只有整单封止才可关闭，未知和尝试级证明均不足。
func TestPERExecutionSeal(t *testing.T) {
	a, f, p, waiting := sealPending(t)
	p.outcome = "UNKNOWN"
	still := approvalConfirm(t, f, entryAction(waiting, "CHECK"))
	if still["executionVersion"] != waiting["executionVersion"] {
		t.Fatal("未知结果改变指令")
	}
	p.outcome = "NOT_APPLIED"
	q := pendingAction(t, f, entryAction(waiting, "CHECK"))
	f.call(t, approvalPath+"change", q, 409)
	// 只有取得整单封止证明时才允许释放。
	p.outcome = "TERMINATED"
	done := approvalConfirm(t, f, entryAction(waiting, "CHECK"))
	if len(p.calls) != 4 || p.calls[3].Mode != "SEAL" || p.calls[3].Identity != p.calls[0].Identity {
		t.Fatal("未按原指令封止")
	}
	a.verifyEnd(t, done)
}

// TestPERExecutionLateSuccess 终止核对期间原批准已生效，不得释放。
func TestPERExecutionLateSuccess(t *testing.T) {
	a, f, p, waiting := sealPending(t)
	p.outcome = "APPLIED"
	got := approvalConfirm(t, f, entryAction(waiting, "CHECK"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if got["execution"] != "APPLIED" || db.HcmPerSeat.Query().OnlyX(ctx).State == "RELEASED" || db.HcmPerClaim.Query().OnlyX(ctx).State != "APPLIED" {
		t.Fatal("权威成功被终止覆盖")
	}
}
