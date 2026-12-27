// 工资卡识别暂不可用时由另一位核对人看过照片并确认持卡人。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestPER0027Manual 已核照片及持卡人即允许人工通过，保留核卡与写入的唯一性。
func TestPER0027Manual(t *testing.T) {
	f := issuedGuard(t)
	q := f.cardRequest(t)
	check := q.Checks.(cardProof27)
	check.check.Recognition = "UNAVAILABLE"
	check.check.OwnerConfirmed = false
	q.Checks = check
	run := func(tx *ent.Tx) error { return q.Confirm(f.ctx, tx) }
	require.Error(t, f.write(run))
	require.Nil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	// 未改动识别状态，没有额外差异，也无需编造原因。
	check.check.OwnerConfirmed = true
	q.Checks = check
	require.NoError(t, f.write(run))
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	review := f.db.Client.HcmPerReview.GetX(f.ctx, q.Command.Claim.ID)
	require.NotNil(t, review.PhotoState)
	require.Equal(t, "MANUAL", *review.PhotoState)
	require.Equal(t, "CONFIRMED", *review.Verdict)
	require.Error(t, f.write(run))
	require.Equal(t, 4, f.db.Client.HcmPerRetention.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}
