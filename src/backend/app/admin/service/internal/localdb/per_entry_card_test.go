// 完整约束内核对整卡采用、证据归属和并发换版。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0027GuardedProof 账套相同也不能借另一修订或另一核对人的证据。
func TestPER0027GuardedProof(t *testing.T) {
	f := issuedGuard(t)
	in := f.pendingCard(t)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	wrong := in.Claim
	wrong.Member, wrong.Binding, wrong.Actor = d.OwnerMember, d.OwnerBindingID, "operator"
	for _, id := range []int64{f.proof(d.RevisionID, in.Claim), f.proof(*in.Adoption.Revision, wrong)} {
		in.Claim.Proof = id
		err := f.write(func(tx *ent.Tx) error { return data.ConfirmCard(f.ctx, tx, in) })
		require.ErrorIs(t, err, roles.ErrConflict)
	}
	// 错误证据不占待办，不切换原有效用途。
	require.Equal(t, "PENDING", f.db.Client.HcmPerReview.Query().OnlyX(f.ctx).State)
	require.Nil(t, f.db.Client.HcmPerProfile.Query().OnlyX(f.ctx).ActiveUntil)
}

// TestPER0027GuardedRace 两个真实命令争用同一工作集合，只能一次换卡。
func TestPER0027GuardedRace(t *testing.T) {
	f := issuedGuard(t)
	in := f.pendingCard(t)
	loser := f.compete(t, func(tx *ent.Tx, id int64) error {
		work := in
		work.Adoption.Command = id
		return data.ConfirmCard(f.ctx, tx, work)
	}, "other")
	require.ErrorIs(t, loser, roles.ErrConflict)
	c, ctx := f.db.Client, f.ctx
	require.Equal(t, "PASSED", c.HcmPerReview.Query().OnlyX(ctx).State)
	// 两份在职工作都在同一时刻切换整卡。
	require.Equal(t, 2, c.HcmPerProfile.Query().CountX(ctx))
	require.Equal(t, 4, c.HcmPerRetention.Query().CountX(ctx))
	verifyEntryGuard(t, f.db)
}
