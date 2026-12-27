// P84 用两份真实工作及原核对记录复核候选范围和离职后的旧申请。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
)

// TestPER0027CompanyExit 甲离职后原核对不得沿用，重新取范围只有乙，原卡仍然有效。
func TestPER0027CompanyExit(t *testing.T) {
	f := issuedGuard(t)
	f.draft.Registration.Subject = "subject"
	in := f.pendingCard(t)
	f.cardDocket(t, in)
	k, a := in.Claim, in.Adoption
	o, pool := f.reviewer(k, a.At)
	q := service.CardApplication{Command: in, Operator: o, Source: pool}
	g := per.ProfileGrant{Action: "checkCard", Actor: k.Actor, Member: k.Member, Binding: k.Binding, Epoch: 1, Authority: pool.Key, Works: []int64{a.Uses[0].Work, a.Uses[1].Work}}
	f.coverage27(t, q, g)
	// 一份真实工作先于核对退出，已经发出的同一请求不能直接按新范围办理。
	f.finishWork25(t, a.Uses[0].Work)
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { _, err := q.Candidates(f.ctx, tx, []per.ProfileGrant{g}); return err }), roles.ErrConflict)
	f.onlySecond27(t, q)
	verifyEntryGuard(t, f.db)
}

// coverage27 按独立来源核准完整工作集，两份局部授权和只有一方全权的委托不能拼接。
func (f entryGuard) coverage27(t *testing.T, q service.CardApplication, g per.ProfileGrant) {
	t.Helper()
	first, second, partial := g, g, g
	first.Works, second.Works = g.Works[:1], g.Works[1:]
	first.Authority, second.Authority = "A", "B"
	partial.Principal, partial.PrincipalWorks = "principal", first.Works
	partial.Delegation = per.ProfileDelegation{ID: 11, Member: 12, Binding: 13, Epoch: 1, Authority: "onlyA"}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		out, err := q.Candidates(f.ctx, tx, []per.ProfileGrant{first, second, partial, g})
		require.Equal(t, []per.ProfileGrant{g}, out)
		return err
	}))
}

// onlySecond27 只验证重新获取时的工作与实际卡片，不把重新取范围当作第二张申请已经办完。
func (f entryGuard) onlySecond27(t *testing.T, q service.CardApplication) {
	t.Helper()
	a := q.Command.Adoption
	uses := f.works25(t)
	require.Equal(t, a.Uses[1:], uses)
	a.Uses = uses
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		ids, err := a.VerifyUses(f.ctx, tx, "subject")
		require.Equal(t, []int64{uses[0].Work}, ids)
		return err
	}))
	// 请示未获核对，不能提前换成待核卡或暗中生成核对结论。
	c := f.db.Client
	old := c.HcmPerProfile.Query().OnlyX(f.ctx)
	require.Equal(t, a.Previous, old.ID)
	require.Nil(t, old.ActiveUntil)
	require.Equal(t, "PENDING", c.HcmPerReview.GetX(f.ctx, q.Command.Claim.ID).State)
	require.Nil(t, c.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
}
