// 旧代、错期和无效回执均不得替当前安排关账。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0051CutProof 逐项替换单个事实，核对预览和提交都拒绝。
func TestPER0051CutProof(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	a.actualCut51(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDelivery.Query().OnlyX(ctx)
	q := pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	db.HcmPerDelivery.UpdateOne(d).SetPayloadDigest("stale").AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"change", q, 409)
	db.HcmPerDelivery.UpdateOne(d).SetPayloadDigest(d.PayloadDigest).SetNextAt(d.NextAt.Add(time.Hour)).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	db.HcmPerDelivery.UpdateOne(d).SetNextAt(d.NextAt).AddVersion(1).ExecX(ctx)
	db.HcmPerExitCurrent.Update().SetCutAt(d.NextAt.Add(-time.Second)).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
}
