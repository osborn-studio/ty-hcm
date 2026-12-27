// P17、P98 核对人或所代表的经办在派发后成为候选别名，旧页不得继续写入。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPER0028LateAlias 派发时原组合法，核实新别名后同一来源须失效，整组关池并拒绝旧页重试。
func TestPER0028LateAlias(t *testing.T) {
	for _, key := range []string{"核对人", "委托人"} {
		t.Run(key, func(t *testing.T) {
			f := issuedGuard(t)
			q, s, _ := f.originals28(t)
			actor := q.Command.Check.Grant.Actor
			if key == "委托人" {
				actor = f.principal28(t, &q)
			}
			// 仅使用已密封的原单和真正的原件检查入口，不能靠缺少接点拒绝。
			q = (directory.NameOriginals{Review: q, Store: s}).Bind()
			invalidate := func(tx *ent.Tx) error { return q.InvalidateChanged(f.ctx, tx) }
			require.ErrorIs(t, f.write(invalidate), roles.ErrConflict)
			f.lateAlias28(t, q, actor)
			f.rejectAlias28(t, q)
			require.NoError(t, f.write(invalidate))
			f.closedAlias28(t, q)
			require.Error(t, f.write(invalidate))
			verifyEntryGuard(t, f.db)
		})
	}
}

// principal28 增加独立的委托来源，原直办来源和委托来源在组失效时都要关闭。
func (f entryGuard) principal28(t *testing.T, q *directory.NameReview) string {
	t.Helper()
	person := f.officer25()
	g := &q.Command.Check.Grant
	g.Principal, g.PrincipalWorks = person.PersonKey, g.Works
	g.Delegation = per.ProfileDelegation{ID: 23, Member: int64(person.MemberID), Binding: person.BindingID, Epoch: 1, Authority: "original"}
	g.Authority = "delegated"
	q.Command.Check.Source = g.Authority
	v := q.Command
	p := f.db.Client.HcmPerTaskPool.Create().SetTenantID(v.Set.Tenant).SetBookID(v.Set.Book).SetReviewID(v.Review).SetGeneration(v.Generation).
		SetMemberID(g.Member).SetBindingID(g.Binding).SetActorKey(g.Actor).SetPrincipalKey(g.Principal).SetSourceKey(g.Authority).SetBasisDigest(v.Set.Basis).SaveX(f.ctx)
	q.Source = data.ReviewSource{Pool: p.ID, Version: p.Version, Key: p.SourceKey, Basis: p.BasisDigest}
	return person.PersonKey
}

// lateAlias28 使用与候选不同的姓名，只改变已核别名，不伪造新增同名候选。
func (f entryGuard) lateAlias28(t *testing.T, q directory.NameReview, key string) {
	t.Helper()
	v := q.Command
	f.db.Client.HcmPerPerson.Create().SetTenantID(v.Set.Tenant).SetOriginBookID(v.Set.Book).SetRevisionID(v.Set.Revision).
		SetPersonKey(key).SetCanonicalID(v.Check.Candidate).SetPersonNo("verified-alias").SetDisplayName("核准历史别名").
		SetProofRef("verified").SetState("MERGED").ExecX(f.ctx)
}

// rejectAlias28 拒绝办理的事务不承担失效写入，不能抢占、留下新意见或改变核查代次。
func (f entryGuard) rejectAlias28(t *testing.T, q directory.NameReview) {
	t.Helper()
	ctx, c := f.ctx, f.db.Client
	before := c.HcmPerEvidence.Query().CountX(ctx)
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return q.Record(ctx, tx) }), roles.ErrConflict)
	require.Equal(t, before, c.HcmPerEvidence.Query().CountX(ctx))
	require.Equal(t, "PENDING", c.HcmPerReview.GetX(ctx, q.Command.Review).State)
	require.Nil(t, c.HcmPerTaskPool.GetX(ctx, q.Source.Pool).ClosedAt)
	require.Equal(t, q.Command.Set.Epoch, c.HcmPerDocket.Query().OnlyX(ctx).MatchEpoch)
}

// closedAlias28 原组有多个办理来源时也应一次全部关闭，升代后不得借旧请求再次核对。
func (f entryGuard) closedAlias28(t *testing.T, q directory.NameReview) {
	t.Helper()
	ctx, c := f.ctx, f.db.Client
	require.Equal(t, "INVALID", c.HcmPerReview.GetX(ctx, q.Command.Review).State)
	require.Equal(t, q.Command.Set.Epoch+1, c.HcmPerDocket.Query().OnlyX(ctx).MatchEpoch)
	pools := c.HcmPerTaskPool.Query().AllX(ctx)
	require.NotEmpty(t, pools)
	if q.Command.Check.Grant.Principal != "" {
		require.Len(t, pools, 2)
	}
	for _, row := range pools {
		require.NotNil(t, row.ClosedAt)
	}
	require.Error(t, f.write(func(tx *ent.Tx) error { return q.Record(ctx, tx) }))
	require.Equal(t, q.Command.Set.Epoch+1, c.HcmPerDocket.Query().OnlyX(ctx).MatchEpoch)
}
