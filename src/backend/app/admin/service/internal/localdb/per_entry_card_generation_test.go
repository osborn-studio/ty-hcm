// 已失效的申请不得切卡。只有核对人失权才保留申请并换代。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0027Generation 按申请失效与核对资格失效分开收回本代来源。
func TestPER0027Generation(t *testing.T) {
	for _, lost := range []bool{true, false} {
		f := issuedGuard(t)
		q := f.cardRequest(t)
		p := q.Checks.(cardProof27)
		if lost {
			p.check.Checker.Works = nil
		} else {
			p.check.Current.Scope.Profile = "replaced"
		}
		q.Checks = p
		run := func(tx *ent.Tx) error { return q.Reassess(f.ctx, tx) }
		require.NoError(t, f.write(run))
		c, ctx := f.db.Client, f.ctx
		row := c.HcmPerReview.GetX(ctx, q.Command.Claim.ID)
		if lost {
			require.Equal(t, "BLOCKED", row.State)
			require.Equal(t, q.Command.Claim.Generation+1, row.Generation)
		} else {
			require.Equal(t, "INVALID", row.State)
			require.Equal(t, q.Command.Claim.Generation, row.Generation)
		}
		require.NotNil(t, c.HcmPerTaskPool.Query().OnlyX(ctx).ClosedAt)
		require.Nil(t, c.HcmPerProfile.Query().OnlyX(ctx).ActiveUntil)
		require.ErrorIs(t, f.write(run), roles.ErrConflict)
		verifyEntryGuard(t, f.db)
	}
}
