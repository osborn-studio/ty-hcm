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
	query := data.CandidateQuery{Tenant: d.TenantID, Document: "CN_ID", Name: f.draft.Registration.Name, Marker: d.BasisDigest}
	return directory.NameReview{Query: query, Operator: op, Source: pool, Command: in}, nameViews{route: route}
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
	f.rejectEvidence28(t, &q, run)
	require.NoError(t, f.write(run))
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	require.Error(t, f.write(run))
	verifyEntryGuard(t, f.db)
}

// rejectEvidence28 原件已看也不能省略候选绑定，或借用另一人的证据。
func (f entryGuard) rejectEvidence28(t *testing.T, q *directory.NameReview, run func(*ent.Tx) error) {
	t.Helper()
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
}

// TestPER0028NewCandidate 建池后新增同名档，旧候选核对不能再通过。
func TestPER0028NewCandidate(t *testing.T) {
	f := issuedGuard(t)
	q, v := f.nameReview(t)
	v.shown = true
	q.Views = v
	a := f.draft.Registration
	// 建池后新增同名人，即使旧证据有效也必须重新核查整组。
	f.db.Client.HcmPerPerson.Create().SetTenantID(int64(a.Tenant)).SetOriginBookID(a.Book).SetRevisionID(f.revision(t, "third", "entry")).
		SetPersonKey("additional").SetPersonNo("additional").SetDisplayName(a.Name).SetProofRef("verified").SetState("ACTIVE").ExecX(f.ctx)
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return q.Record(f.ctx, tx) }), roles.ErrConflict)
	require.Equal(t, "PENDING", f.db.Client.HcmPerReview.Query().OnlyX(f.ctx).State)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return q.InvalidateChanged(f.ctx, tx) }))
	require.Equal(t, "INVALID", f.db.Client.HcmPerReview.Query().OnlyX(f.ctx).State)
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	require.Equal(t, q.Command.Set.Epoch+1, f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).MatchEpoch)
	require.Error(t, f.write(func(tx *ent.Tx) error { return q.InvalidateChanged(f.ctx, tx) }))
	verifyEntryGuard(t, f.db)
}

// TestPER0028EvidenceChecks 证明须绑定受核人、核实意见、资料依据及实际授权。
func TestPER0028EvidenceChecks(t *testing.T) {
	f := issuedGuard(t)
	q, v := f.nameReview(t)
	v.shown = true
	q.Views = v
	q.Command.ProofFor = func(_ context.Context, _ *ent.Tx, b data.NameEvidence) error {
		want := q.Command.Check
		want.Viewed = true
		require.Equal(t, want, b.Check)
		return roles.ErrForbidden
	}
	run := func(tx *ent.Tx) error { return q.Record(f.ctx, tx) }
	require.ErrorIs(t, f.write(run), roles.ErrForbidden)
	require.Equal(t, "PENDING", f.db.Client.HcmPerReview.Query().OnlyX(f.ctx).State)
}
