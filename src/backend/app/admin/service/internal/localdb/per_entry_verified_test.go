// 登记在同一原单内核实，关联失败一并回滚，不建正式人员。
package localdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0023Verified 发单与重复请求都以当前修订处理，登记关联只在首次受理触发。
func TestPER0023Verified(t *testing.T) {
	f := guardedEntry(t)
	count := 0
	f.draft.Registration.AfterVerified = func(ctx context.Context, tx *ent.Tx, v data.VerifiedEntry) error {
		count++
		r := tx.HcmPerRegistration.GetX(ctx, v.ID)
		d := tx.HcmPerDocket.Query().OnlyX(ctx)
		require.Equal(t, "VERIFIED", r.State)
		require.Equal(t, f.draft.Registration.VerifiedRef, *r.VerifiedRef)
		require.Equal(t, r.Version, v.Version)
		require.Equal(t, d.RevisionID, v.Revision)
		require.Equal(t, d.CaseID, *r.CaseID)
		if count == 1 {
			return roles.ErrConflict
		}
		return nil
	}
	_, err := f.issue()
	require.ErrorIs(t, err, roles.ErrConflict)
	require.Zero(t, f.db.Client.HcmPerRegistration.Query().CountX(f.ctx))
	require.Zero(t, f.db.Client.HcmPerEntryAccess.Query().CountX(f.ctx))
	id, err := f.issue()
	require.NoError(t, err)
	again, err := f.issue()
	require.NoError(t, err)
	require.Equal(t, id, again)
	require.Equal(t, 2, count)
	verifyEntryGuard(t, f.db)
}
