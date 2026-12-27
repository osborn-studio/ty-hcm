// 同名核查的真实池行、原件核看用途与候选证据不能相互替代。
package localdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// nameViews 仅在夹具记录公共核看接口所收到的本次办理定位。
type nameViews struct {
	route per.ViewRoute // 预期核查来源
	shown bool          // 当前材料是否已实际展示
}

// CompleteOriginals 核对只用逐件核看，不允许用齐备结果代替。
func (nameViews) CompleteOriginals(context.Context, *ent.Tx, directory.ApprovalRevisions) (map[int64]bool, error) {
	return nil, roles.ErrForbidden
}

// RequireViewed 核对实际来源及用途。
func (m nameViews) RequireViewed(_ context.Context, _ *ent.Tx, r per.ViewRoute) error {
	if !m.shown || r != m.route {
		return roles.ErrForbidden
	}
	return nil
}

// nameReview 真实参与人、登记和任务池，核看由合成资料代替。
func (f entryGuard) nameReview(t *testing.T) (directory.NameReview, nameViews) {
	t.Helper()
	in := f.pendingName(t)
	g := in.Check.Grant
	k := data.ReviewClaim{ID: in.Review, Book: in.Set.Book, Generation: in.Generation, Expected: in.Expected, Basis: in.Set.Basis, Proof: in.Check.Proof,
		Member: g.Member, Binding: g.Binding, Actor: g.Actor}
	op, pool := f.reviewer(k, in.At)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	route := per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(op.Actor.UserID), Binding: g.Binding, Case: d.CaseID, Revision: d.RevisionID,
		OwnerEpoch: d.OwnerEpoch, Pool: pool.Pool, Generation: in.Generation, Review: in.Review, Purpose: "NAME"}
	return directory.NameReview{Operator: op, Source: pool, Command: in}, nameViews{route: route}
}

// TestPER0028CandidateEvidence 缺公共核看、错候选和无绑定接点全部拒绝；正确核查关闭同代来源。
func TestPER0028CandidateEvidence(t *testing.T) {
	f := issuedGuard(t)
	q, v := f.nameReview(t)
	run := func(tx *ent.Tx) error { return q.Record(f.ctx, tx) }
	require.Error(t, f.write(run))
	q.Views = v
	require.Error(t, f.write(run))
	v.shown = true
	q.Views = v
	original := q.Command.ProofFor
	q.Command.ProofFor = nil
	require.Error(t, f.write(run))
	q.Command.ProofFor = func(ctx context.Context, tx *ent.Tx, b data.NameEvidence) error {
		b.Candidate++
		return original(ctx, tx, b)
	}
	require.ErrorIs(t, f.write(run), roles.ErrConflict)
	require.Equal(t, "PENDING", f.db.Client.HcmPerReview.Query().OnlyX(f.ctx).State)
	q.Command.ProofFor = original
	require.NoError(t, f.write(run))
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	require.Error(t, f.write(run))
	verifyEntryGuard(t, f.db)
}
