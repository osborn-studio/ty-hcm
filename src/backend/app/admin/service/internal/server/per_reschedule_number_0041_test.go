// 改期仅复核原入职的同公司留号，号尽和等待重核不能另取一号。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0041ExhaustedNumberHTTP 审批中核尽，旧同意不能切代，撤回后也不能另送。
func TestPER0041ExhaustedNumberHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	in := f.input(0, "date-number")
	child := f.reader.call(t, datePath41+"submit", in, 200)
	item := dateDeskItem41(t, f.x, child)
	q := pendingAction(t, f.checker, approvalAction(item, "APPROVE"))
	f.exhaustOriginal41(t)
	f.checker.call(t, approvalPath+"change", q, 409)
	require.Equal(t, child["state"], f.read(t, in)["state"])
	f.checker.call(t, approvalPath+"preview", approvalAction(item, "APPROVE"), 409)
	// 只结束改期，保留原留号的等待状态。
	approvalConfirm(t, f.reader, approvalAction(item, "WITHDRAW"))
	f.checkNumberStep41(t, "BLOCKED")
}

// exhaustOriginal41 在同一事务模拟公司号段核尽及原单转等待。
func (f *dateFlow41) exhaustOriginal41(t *testing.T) {
	t.Helper()
	db, ctx := f.x.db.Client, f.x.ctx
	hold := db.HcmPerNumberHold.Query().OnlyX(ctx)
	series := db.HcmPerSeries.GetX(ctx, hold.SeriesID)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	tx.HcmPerCounter.UpdateOneID(series.CounterID).SetNextValue(100000).AddVersion(1).ExecX(ctx)
	tx.HcmPerSeries.UpdateOne(series).SetVerifiedMax(99999).SetState("EXHAUSTED").AddVersion(1).ExecX(ctx)
	tx.HcmPerNumberHold.UpdateOne(hold).SetState("WAITING").AddVersion(1).ExecX(ctx)
	ensure(t, tx.Commit())
}

// checkNumberStep41 送审拒绝不新占、不发号、原执行仍在。
func (f *dateFlow41) checkNumberStep41(t *testing.T, want string) {
	t.Helper()
	q := f.input(0, "number-preview")
	delete(q, "reason")
	require.Equal(t, want, f.reader.call(t, datePath41+"preview", q, 200)["action"])
	f.reader.call(t, datePath41+"submit", f.input(0, "number-refused"), 409)
	require.Equal(t, "WAITING", f.db.Client.HcmPerNumberHold.Query().OnlyX(f.x.ctx).State)
	require.Equal(t, "READY", originalExecution41(t, f.x, f.docket).State)
}

// TestPER0041WaitingNumberHTTP 暂缺留额只能等待，不可标为号尽。
func TestPER0041WaitingNumberHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	db, ctx := f.db.Client, f.x.ctx
	hold := db.HcmPerNumberHold.Query().OnlyX(ctx)
	db.HcmPerNumberHold.UpdateOne(hold).SetState("WAITING").AddVersion(1).ExecX(ctx)
	f.checkNumberStep41(t, "WAIT")
}
