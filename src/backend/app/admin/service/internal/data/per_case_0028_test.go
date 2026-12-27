// 查重必须先查整家企业，再由权限层裁剪。并发核对不得覆盖先提交的意见。
package data

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
	"testing"
	"time"
)

// TestPER0028Find 已清证件保留标记指向旧档，同时命中根姓名，归并前不裁剪。
func TestPER0028Find(t *testing.T) {
	ctx, c := entryDB(t)
	p := profilePerson(ctx, c, "root", nil)
	a := profilePerson(ctx, c, "alias", &p.ID)
	c.HcmPerPerson.UpdateOne(a).SetDisplayName("旧姓名").ExecX(ctx)
	id := profileSecret(ctx, c, ProfileAdoption{Tenant: 1, Field: "ID", Person: a.ID, Command: 1})
	q := CandidateQuery{Tenant: 1, Name: p.DisplayName, Document: "CN_ID", Marker: strings.Repeat("d", 64)}
	c.HcmPerSecret.UpdateOneID(id).SetMarker(q.Marker).SetPurgedAt(time.Now()).ClearCipher().SetEraseState("PURGED").ExecX(ctx)
	// P43、P61 保留已清历史证件的采用依据，孤立的申请密文不能作为本人证件。
	c.HcmPerProfile.Create().SetTenantID(1).SetPersonID(a.ID).SetCommandID(1).SetSecretID(id).
		SetFieldCode("ID").SetEdition(1).SetActiveFrom(time.Now().Add(-time.Hour)).SetActiveUntil(time.Now()).ExecX(ctx)
	// 核对时只应接触原档和根的引用。
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	rows, err := LockCandidates(ctx, tx, q)
	require.NoError(t, tx.Rollback())
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, p.ID, rows[1].Root)
	require.True(t, rows[1].Strong && !rows[0].Strong && !rows[1].Visible)
}

// TestPER0028History 本企历史核准标识也要查，跨企业不能串档。
func TestPER0028History(t *testing.T) {
	ctx, c := entryDB(t)
	p := profilePerson(ctx, c, "prior", nil)
	q := CandidateQuery{Tenant: 1, Name: "新名", Document: "CN_ID", Marker: strings.Repeat("a", 64)}
	c.HcmPerIdentifier.Create().SetPersonID(p.ID).SetTenantID(1).SetOriginBookID(3).SetRevisionID(1).SetKind("VERIFIED").
		SetNamespace(q.Document).SetValueKey(q.Marker).SetSourceKey("origin").SetProofRef("ok").SetValidFrom(time.Now()).ExecX(ctx)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	// 同一标记不能命中另一企业的人员。
	rows, err := LockCandidates(ctx, tx, q)
	q.Tenant = 2
	other, err2 := LockCandidates(ctx, tx, q)
	require.NoError(t, tx.Rollback())
	require.NoError(t, err)
	require.NoError(t, err2)
	require.Len(t, rows, 1)
	require.True(t, rows[0].Strong)
	require.Empty(t, other)
}

// nameCommand 当前候选绑定同一修订下的核看、证据和经办人。
func nameCommand(ctx context.Context, c *ent.Client) NameCommand {
	p := profilePerson(ctx, c, "subject", nil)
	b := strings.Repeat("b", 64)
	s := perstore.CandidateSet{Tenant: 1, Book: 5, Revision: 7, Epoch: 1, Binding: 8, Basis: b, Subject: "applicant", Handlers: []string{"maker"},
		Rows: []perstore.Candidate{{ID: p.ID, Root: p.ID, Version: p.Version, RootVersion: p.Version, Person: p.PersonKey, Owner: p.PersonKey,
			Visible: true, Works: []int64{1}, Photo: "AVAILABLE"}}}
	row := c.HcmPerReview.Create().SetTenantID(1).SetBookID(5).SetRevisionID(7).SetKind("NAME").SetObjectKey("person").
		SetGeneration(1).SetMatchEpoch(s.Epoch).SetCandidateID(p.ID).SetSetDigest(s.Digest()).SetPhotoState("AVAILABLE").
		SetState("PENDING").SetBasisDigest(b).SetCommandID(1).SetMemberID(7).SetBindingID(8).SetActorKey("maker").SaveX(ctx)
	grant := per.ProfileGrant{Action: "checkName", Actor: "checker", Member: 11, Binding: 12, Works: []int64{1}, Authority: "current"}
	// 不同核对人必须持有本人实际取得的凭据。
	seededReviewProof(ctx, c, s.Revision, ReviewClaim{Proof: 41, Book: s.Book, Member: 11, Binding: 12, Actor: "checker"})
	seededReviewProof(ctx, c, s.Revision, ReviewClaim{Proof: 42, Book: s.Book, Member: 13, Binding: 14, Actor: "second"})
	proofFor := func(_ context.Context, _ *ent.Tx, e NameEvidence) error {
		if e.Candidate != p.ID || e.Version != p.Version || e.Review != row.ID || e.Digest != s.Digest() || e.Proof != 41 && e.Proof != 42 {
			return roles.ErrConflict
		}
		return nil
	}
	return NameCommand{ProofFor: proofFor, Set: s, Review: row.ID, Expected: row.Version, Generation: 1, Command: 3, At: time.Now(),
		Check: perstore.NameCheck{Candidate: p.ID, Version: p.Version, Set: s.Digest(), Bound: 12, Source: "current", Proof: 41, Reason: 21,
			Grant: grant, Verdict: "DIFFERENT", Allowed: true, Viewed: true, NewID: true}}
}

// claimName 独立事务模拟两个工作台处理同一条待办。
func claimName(ctx context.Context, c *ent.Client, in NameCommand) error {
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	if err = RecordName(ctx, tx, in); err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// TestPER0028Claim 并发一人一票只有第一条有效，旧组摘要和缺证据不得抢占。
func TestPER0028Claim(t *testing.T) {
	ctx, c := entryDB(t)
	in := nameCommand(ctx, c)
	for _, edit := range []func(*NameCommand){
		func(k *NameCommand) { k.Set.Epoch++ }, func(k *NameCommand) { k.Check.Proof = 0 }, func(k *NameCommand) { k.Generation++ },
		func(k *NameCommand) { k.Check.Proof = 42 },
		func(k *NameCommand) { k.Set.Handlers = []string{"other"}; k.Check.Set = k.Set.Digest() },
		func(k *NameCommand) { k.Check.Grant.Principal = "maker"; k.Check.Grant.PrincipalWorks = []int64{1} },
	} {
		// 拦下的每次尝试都回滚，不得提前抢占。
		bad := in
		edit(&bad)
		require.Error(t, claimName(ctx, c, bad))
	}
	require.Equal(t, "PENDING", c.HcmPerReview.Query().OnlyX(ctx).State)
	raceName(t, ctx, c, in)
}

// raceName 结果和证据必须来自同一位核对人。
func raceName(t *testing.T, ctx context.Context, c *ent.Client, in NameCommand) {
	other := in
	other.Check.Grant.Actor, other.Check.Grant.Member, other.Check.Grant.Binding = "second", 13, 14
	other.Command, other.Check.Proof, other.Check.Bound, other.Check.Verdict = 4, 42, 14, "SAME"
	done := make(chan error, 2)
	go func() { done <- claimName(ctx, c, in) }()
	go func() { done <- claimName(ctx, c, other) }()
	a, b := <-done, <-done
	if a == nil {
		a, b = b, a
	}
	require.NoError(t, b)
	require.ErrorIs(t, a, roles.ErrConflict)
	assertNameWinner(t, c.HcmPerReview.Query().OnlyX(ctx), in, other)
}

// assertNameWinner 逐项核对意见、证据和命令。
func assertNameWinner(t *testing.T, row *ent.HcmPerReview, in, other NameCommand) {
	if *row.CheckActorKey == "second" {
		in = other
	}
	require.Equal(t, in.Check.Verdict, *row.Verdict)
	require.Equal(t, in.Check.Proof, *row.ProofID)
	require.Equal(t, in.Command, *row.CheckCommandID)
}
