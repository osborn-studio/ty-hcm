// 接手重建组后，新核对人按同一重建摘要打开候选并交结论。
package server_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0028TakeoverCheck 接手后的组摘要与核对页、交结论同源，旧组依据不再沿用。
func TestPER0028TakeoverCheck(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	reviewer := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(reviewer.UserID), "checkName")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	db.HcmPerDocket.UpdateOne(a.docket).SetBasisDigest(strings.Repeat("b", 64)).AddVersion(1).ExecX(ctx)
	a.nameRow(t, "P0028")
	// 候选带一份在职工作，重建组须把真实工作范围计入同一摘要。
	work := a.employ28(t, db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0028")).OnlyX(ctx))
	db.HcmPerReview.Update().SetPhotoState("AVAILABLE").ExecX(ctx)
	approvalConfirm(t, a.officer, a.in)
	doc, r, set := a.rebuilt28(t, []int64{work})
	// 打开候选的现行组条件与交结论的更新条件完全一致。
	require.Equal(t, doc.MatchEpoch, *r.MatchEpoch)
	require.Equal(t, doc.BasisDigest, r.BasisDigest)
	require.Equal(t, set.Digest(), *r.SetDigest)
	a.claim28(t, doc, r, set)
}

// employ28 给候选登记一份在职工作，供接手组按真实工作范围冻结。
func (a *takeoverSample) employ28(t *testing.T, p *ent.HcmPerPerson) int64 {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	day, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).
		SetEmploymentNo("E-P0028").SetPersonID(p.ID).SetEmployerKey("co1").SetRelationKind("FULL").
		SetRelationProof("proof-p0028").SetLastEventID(1).SetHiredOn(day).SetValidFrom(day).SaveX(ctx)
	a.segment28(t, tx, job.ID, p.RevisionID)
	ensure(t, tx.Commit())
	return job.ID
}

// segment28 主职段完整覆盖雇佣期间，满足雇佣关系的最小合法约束。
func (a *takeoverSample) segment28(t *testing.T, tx *ent.Tx, job, revision int64) {
	t.Helper()
	jobRow := tx.HcmPerEmployment.GetX(a.ctx28(t), job)
	tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(revision).SetEmploymentID(jobRow.ID).
		SetKind("PRIMARY").SetOrgID(4001).SetSegmentNo("E-P0028").SetValidFrom(jobRow.ValidFrom).SetWorksiteKey("co1").
		SetSiteZone("Asia/Shanghai").SetPositionKey("position").SetShareKey("share").SetFte("1").SetQuotaKey("quota").
		SetOccupancyKey("co1").SetPayGroup("group").SetPayorKey("co1").SetCurrency("CNY").SetProofRef("checked").ExecX(a.ctx28(t))
}

// ctx28 使用系统上下文写入本用例的合成数据。
func (a *takeoverSample) ctx28(t *testing.T) context.Context {
	t.Helper()
	return viewer.NewSystemViewerContext(t.Context())
}

// rebuilt28 按核对页规则从原单和候选重建当前组，不读取旧行摘要。
func (a *takeoverSample) rebuilt28(t *testing.T, works []int64) (*ent.HcmPerDocket, *ent.HcmPerReview, perstore.CandidateSet) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	doc := db.HcmPerDocket.Query().OnlyX(ctx)
	r := db.HcmPerReview.Query().Where(hcmperreview.State("PENDING")).OnlyX(ctx)
	p := db.HcmPerPerson.GetX(ctx, *r.CandidateID)
	set := perstore.CandidateSet{Tenant: doc.TenantID, Book: doc.BookID, Revision: doc.RevisionID, Epoch: doc.MatchEpoch, Binding: doc.OwnerBindingID,
		Basis: doc.BasisDigest, Subject: doc.SubjectKey, Handlers: []string{"m1", "m2"}, Rows: []perstore.Candidate{
			{ID: p.ID, Version: p.Version, Person: p.PersonKey, Root: p.ID, RootVersion: p.Version, Owner: p.PersonKey, Visible: true, Photo: "AVAILABLE", Works: works}}}
	return doc, r, set
}

// claim28 同一事务内留下查看证据并交结论，组不符或缺证明都会被拒绝。
func (a *takeoverSample) claim28(t *testing.T, doc *ent.HcmPerDocket, r *ent.HcmPerReview, set perstore.CandidateSet) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.checkName")).OnlyX(ctx)
	b := db.HcmPersonBinding.GetX(ctx, g.BindingID)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	cmd := a.command28(t, tx, doc, b.PersonKey)
	proof := a.proof28(t, tx, doc, cmd.ID)
	// 结论同时绑定现行组摘要、真实核对成员和查看证据。
	in := data.NameCommand{Set: set, Review: r.ID, Expected: r.Version, Generation: r.Generation, At: time.Now().UTC(), Command: cmd.ID,
		ProofFor: func(context.Context, *ent.Tx, data.NameEvidence) error { return nil },
		Check: perstore.NameCheck{Candidate: *r.CandidateID, Version: set.Rows[0].Version, Set: set.Digest(), Bound: b.ID, Source: "current",
			Proof: proof, Reason: 5, Verdict: "DIFFERENT", NewID: true, Allowed: true, Viewed: true,
			Grant: per.ProfileGrant{Action: "checkName", Actor: b.PersonKey, Member: g.MembershipID, Binding: b.ID, Authority: "current", Works: set.Rows[0].Works}}}
	ensure(t, data.RecordName(ctx, tx, in))
	ensure(t, tx.Commit())
	got := db.HcmPerReview.GetX(ctx, r.ID)
	if got.State != "PASSED" || got.Verdict == nil || *got.Verdict != "DIFFERENT" || got.CheckActorKey == nil || *got.CheckActorKey != b.PersonKey {
		t.Fatal("接手后的新核对人不能交结论")
	}
}

// command28 结论来源命令使用真实核对账号登记。
func (a *takeoverSample) command28(t *testing.T, tx *ent.Tx, doc *ent.HcmPerDocket, actor string) *ent.HcmCommand {
	t.Helper()
	key := rand.Text()
	return tx.HcmCommand.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetActorKey(actor).SetActionCode("PER_NAME_CHECK").
		SetObjectKey(fmt.Sprintf("docket:%d", doc.ID)).SetRequestKey(key).SetRequestDigest(fmt.Sprintf("%x", sha256.Sum256([]byte(key)))).
		SetTraceID(key).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(doc.RevisionID)).SaveX(a.ctx28(t))
}

// proof28 被查看证据绑定本次修订、核对成员和实际候选组。
func (a *takeoverSample) proof28(t *testing.T, tx *ent.Tx, doc *ent.HcmPerDocket, cmd int64) int64 {
	t.Helper()
	g := tx.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.checkName")).OnlyX(a.ctx28(t))
	b := tx.HcmPersonBinding.GetX(a.ctx28(t), g.BindingID)
	return tx.HcmPerEvidence.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetRevisionID(doc.RevisionID).SetCommandID(cmd).
		SetMemberID(g.MembershipID).SetBindingID(b.ID).SetActorKey(b.PersonKey).SetEventKey("NAME_VIEW").SetEdition(1).
		SetBasis([]byte(`{"view":"name"}`)).SetDigest(strings.Repeat("c", 64)).SaveX(a.ctx28(t)).ID
}

// TestPER0028TakeoverVersion 接手时人没换但档案版本或归并已变，旧结论不得沿用。
func TestPER0028TakeoverVersion(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	reviewer := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(reviewer.UserID), "checkName")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	db.HcmPerDocket.UpdateOne(a.docket).SetBasisDigest(strings.Repeat("b", 64)).AddVersion(1).ExecX(ctx)
	a.nameRow(t, "P0028")
	old := db.HcmPerReview.Query().Order(ent.Asc(hcmperreview.FieldID)).FirstX(ctx)
	// 候选档案版本推进，成员与人员号不变。
	db.HcmPerPerson.UpdateOneID(*old.CandidateID).AddVersion(1).ExecX(ctx)
	db.HcmPerReview.Update().SetPhotoState("AVAILABLE").ExecX(ctx)
	approvalConfirm(t, a.officer, a.in)
	doc, r, set := a.rebuilt28(t, nil)
	// 旧行保持原结论，新组另起一代，摘要不可复用。
	require.Equal(t, "INVALID", db.HcmPerReview.GetX(ctx, old.ID).State)
	require.NotEqual(t, old.ID, r.ID)
	require.Equal(t, int32(2), r.Generation)
	require.Equal(t, doc.MatchEpoch, *r.MatchEpoch)
	require.Equal(t, set.Digest(), *r.SetDigest)
	require.NotEqual(t, *old.SetDigest, *r.SetDigest)
}
