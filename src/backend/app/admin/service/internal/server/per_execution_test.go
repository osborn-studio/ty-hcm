// 真实审批、独立服务资格与原执行版本在同一隔离库复核。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// executionReady 提交并终审，不在批准时派发。
func executionReady(t *testing.T, a *approvalEnv) object {
	t.Helper()
	out := a.submitApproval(t)
	return approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
}

// entryAction 必须带独立执行版本，审批版本不能代替执行版本。
func entryAction(v object, action string) object {
	q := approvalAction(v, action)
	q["executionVersion"] = v["executionVersion"]
	return q
}

// TestPERExecutionNoService 未接入执行服务时指令受阻，原件、来源和预占均保留。
func TestPERExecutionNoService(t *testing.T) {
	a := approvalSetup(t)
	out := executionReady(t, a)
	if out["executionVersion"] != "1" {
		t.Fatal("终审缺少执行版本")
	}
	q := entryAction(out, "DISPATCH")
	a.checker.call(t, approvalPath+"preview", q, 403)
	blocked := approvalConfirm(t, a.reader, q)
	if blocked["execution"] != "BLOCKED" || blocked["executionVersion"] != "2" || blocked["issue"] != "PER_SERVICE" {
		t.Fatal("未接通服务时必须明确受阻")
	}
	// 无任何投递尝试，也不提前释放。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmExecution.Query().OnlyX(ctx).AttemptNo != 0 || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("不可用的服务产生了副作用")
	}
}
