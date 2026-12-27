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
		q.Checks = changedCard27(q.Checks.(cardProof27), lost)
		run := func(tx *ent.Tx) error { return q.Reassess(f.ctx, tx) }
		require.NoError(t, f.write(run))
		c, ctx := f.db.Client, f.ctx
		row := c.HcmPerReview.GetX(ctx, q.Command.Claim.ID)
		// 仅核对人失权时允许保留申请并换代。
		if lost {
			require.Equal(t, "BLOCKED", row.State)
			require.Equal(t, q.Command.Claim.Generation+1, row.Generation)
		} else {
			require.Equal(t, "INVALID", row.State)
			require.Equal(t, q.Command.Claim.Generation, row.Generation)
		}
		// 两种失效都不得改变正在使用的整卡或保留原来源。
		require.NotNil(t, c.HcmPerTaskPool.Query().OnlyX(ctx).ClosedAt)
		require.Nil(t, c.HcmPerProfile.Query().OnlyX(ctx).ActiveUntil)
		require.ErrorIs(t, f.write(run), roles.ErrConflict)
		verifyEntryGuard(t, f.db)
	}
}

// changedCard27 区分核对人权限丢失和原资料被替换。
func changedCard27(p cardProof27, lost bool) cardProof27 {
	if lost {
		p.check.Checker.Works = nil
	} else {
		p.check.Current.Scope.Profile = "replaced"
	}
	return p
}
