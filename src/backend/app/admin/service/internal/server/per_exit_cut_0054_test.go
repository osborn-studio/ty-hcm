// 凭据每步重新核查，未知结果不封旧执行。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0054CutConflict 三步分别更动原代意图或成功回执。
func TestPER0054CutConflict(t *testing.T) {
	for _, stage := range []string{"verify", "submit", "approve"} {
		t.Run(stage, func(t *testing.T) {
			a := verified0054(t)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			who, q := a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT")
			// 逐步推进到对应动作，不修改已有证据；未明结果不能当作成功。
			if stage == "verify" {
				db.HcmPerDelivery.Update().SetState("CHECKING").SetAttempt(1).AddVersion(1).ExecX(ctx)
			} else {
				who, q = a.cutConflict0054(t, stage)
			}
			who.call(t, approvalPath+"preview", q, 409)
			if db.HcmPerExitCurrent.Query().OnlyX(ctx).ClosedAt != nil {
				t.Fatal("原单错误封存")
			}
		})
	}
}

// cutConflict0054 DONE 没有有效引用，成功回执也不能用他代载荷。
func (a *closing0017) cutConflict0054(t *testing.T, stage string) (*fixture, object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := entryAction(a.ready, "EXIT_REPLACE")
	if stage == "submit" {
		db.HcmPerExitCurrent.Update().SetCutAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
		db.HcmPerDelivery.Update().SetState("DONE").SetAttempt(1).SetReceiptKey("cut-once").AddVersion(1).ExecX(ctx)
		return a.officer, q
	}
	sent := approvalConfirm(t, a.officer, q)
	a.currentCut0054(t)
	db.HcmPerDelivery.Update().SetPayloadDigest("invalid").AddVersion(1).ExecX(ctx)
	return a.checker, approvalAction(sent, "APPROVE")
}
