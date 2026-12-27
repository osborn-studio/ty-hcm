// 同名候选的真实组代、审批修订与核对人凭据同时复核。
package localdb

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// pendingName 使用企业内另一名已有员工及其在职工作。
func (f entryGuard) pendingName(t *testing.T) data.NameCommand {
	t.Helper()
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	p := f.person(f.revision(t, "other", "entry"))
	works := f.works(t, p)
	ids := []int64{works[0].Work, works[1].Work}
	set := perstore.CandidateSet{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Epoch: d.MatchEpoch, Binding: d.OwnerBindingID, Basis: d.BasisDigest,
		Subject: d.SubjectKey, Handlers: []string{"operator"}, Rows: []perstore.Candidate{{ID: p.ID, Root: p.ID, Version: p.Version, RootVersion: p.Version,
			Person: p.PersonKey, Owner: p.PersonKey, Visible: true, Works: ids, Photo: "AVAILABLE"}}}
	// 实际核对人不使用经办人的绑定和授权。
	r := f.db.Client.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetKind("NAME").SetObjectKey("person").
		SetGeneration(1).SetMatchEpoch(d.MatchEpoch).SetCandidateID(p.ID).SetSetDigest(set.Digest()).SetPhotoState("AVAILABLE").SetState("PENDING").
		SetBasisDigest(d.BasisDigest).SetCommandID(f.command("requestName", "operator")).SetMemberID(d.OwnerMember).SetBindingID(d.OwnerBindingID).SetActorKey("operator").SaveX(f.ctx)
	k := f.claim(r)
	grant := per.ProfileGrant{Action: "checkName", Actor: k.Actor, Member: k.Member, Binding: k.Binding, Works: ids, Authority: "current"}
	check := perstore.NameCheck{Candidate: p.ID, Version: p.Version, Set: set.Digest(), Bound: k.Binding, Source: grant.Authority, Proof: k.Proof, Reason: f.secret(p.ID, "reason"),
		Grant: grant, Verdict: "DIFFERENT", Allowed: true, Viewed: true, NewID: true}
	want := data.NameEvidence{Check: check, Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Review: r.ID, Generation: r.Generation, Candidate: p.ID,
		Version: p.Version, Epoch: d.MatchEpoch, Digest: set.Digest(), Proof: k.Proof}
	return data.NameCommand{ProofFor: nameProof28(want), Set: set, Review: r.ID, Expected: r.Version, Generation: r.Generation, At: time.Now().UTC(), Command: f.command("checkName", k.Actor),
		Check: check}
}

// nameProof28 完整比对核对人的意见、授权及候选范围，任一错配都要退回。
func nameProof28(want data.NameEvidence) data.NameProofCheck {
	return func(_ context.Context, _ *ent.Tx, e data.NameEvidence) error {
		if !reflect.DeepEqual(e, want) {
			return roles.ErrConflict
		}
		return nil
	}
}

// TestPER0028GuardedClaim 同名核实不借旧修订依据，当前证据仍只可抢占一次。
func TestPER0028GuardedClaim(t *testing.T) {
	f := issuedGuard(t)
	v := f.pendingName(t)
	bad := v
	g := v.Check.Grant
	bad.Check.Proof = f.proof(f.revision(t, "other", "entry"), data.ReviewClaim{Member: g.Member, Binding: g.Binding, Actor: g.Actor})
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return data.RecordName(f.ctx, tx, bad) }), roles.ErrConflict)
	// 不同请求号不能重复抢占同组同一候选。
	loser := f.compete(t, func(tx *ent.Tx, id int64) error {
		q := v
		q.Command = id
		return data.RecordName(f.ctx, tx, q)
	}, g.Actor)
	require.ErrorIs(t, loser, roles.ErrConflict)
	r := f.db.Client.HcmPerReview.Query().OnlyX(f.ctx)
	require.Equal(t, "PASSED", r.State)
	require.Equal(t, v.Check.Proof, *r.ProofID)
	verifyEntryGuard(t, f.db)
}
