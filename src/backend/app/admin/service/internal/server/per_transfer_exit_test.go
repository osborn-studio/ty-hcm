// 核准离职先于调店确认提交，失效的预览不能覆盖新的雇佣事实。
package server_test

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERTransferExit 交错提交离职事实和调店命令，旧预览应失效。
func TestPERTransferExit(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	out := a.authorize(t, "co1", a.day)
	cmd := entryAction(out, "DISPATCH")
	preview := a.reader.call(t, approvalPath+"preview", cmd, 200)
	a.exitBeforeConfirmation(t)
	cmd["proof"], cmd["requestId"] = preview["proof"], rand.Text()
	a.reader.call(t, approvalPath+"change", cmd, 409)
	// 已结束的雇佣不得复活，接收店仍须处置原预约。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef == nil || db.HcmPerSegment.Query().OnlyX(ctx).OrgID != 4001 || db.HcmPerSeat.Query().Where(hcmperseat.State("HELD")).OnlyX(ctx).UnitKey != "unit2" {
		t.Fatal("调动错误覆盖离职结果或释放了预约")
	}
}

// exitBeforeConfirmation 只构造离职已提交的隔离事实，不提前实现离职接口。
func (a *transferEnv) exitBeforeConfirmation(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	tx.HcmPerEmployment.Update().SetValidUntil(a.day).SetExitRef("approved-exit").ExecX(ctx)
	tx.HcmPerSegment.Update().SetValidUntil(a.day).ExecX(ctx)
	tx.HcmPerTerm.Update().SetValidUntil(a.day).ExecX(ctx)
	tx.HcmPerIdentifier.Update().SetValidUntil(a.day).ExecX(ctx)
	// 离职仅释放原来的实占。
	tx.HcmPerSeat.Update().Where(hcmperseat.State("USED")).SetValidUntil(a.day).AddVersion(1).SetState("RELEASED").SetReleaseRef("approved-exit").SetReleasedAt(time.Now()).ExecX(ctx)
	tx.HcmPerBasis.Update().SetValidUntil(a.day).ExecX(ctx)
	ensure(t, tx.Commit())
}
