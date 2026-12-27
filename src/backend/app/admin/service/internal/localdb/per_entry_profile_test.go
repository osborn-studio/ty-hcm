// 实库夹具同时使用原单、另单修订、人员档案与两个用工公司，不接入真实资料服务。
package localdb

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// revision 核对事项独立修订，不借用发单原修订。
func (f entryGuard) revision(t *testing.T, company, kind string) int64 {
	t.Helper()
	ctx := f.ctx
	var id int64
	require.NoError(t, f.write(func(c *ent.Tx) error {
		a := f.draft.Registration
		root := c.HcmCase.Create().SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetCompanyKey(company).SetObjectKey(rand.Text()).SetBusinessCode("PER").SaveX(ctx)
		id = c.HcmRevision.Create().SetTenantID(root.TenantID).SetBookID(root.BookID).SetCaseID(root.ID).SetSubjectKey(a.Subject).
			SetRevisionNo(root.CurrentNo).SetOwnerMemberID(int64(a.Issuer)).SetOwnerBindingID(f.draft.Binding).SetFormKey(kind).
			SetFormVersion("1").SetApprovalState("DRAFT").SetPayload([]byte("{}")).SaveX(ctx).ID
		return nil
	}))
	return id
}

// person 为合成同名候选或换卡人建立独立档案。
func (f entryGuard) person(revision int64) *ent.HcmPerPerson {
	a := f.draft.Registration
	return f.db.Client.HcmPerPerson.Create().SetTenantID(int64(a.Tenant)).SetOriginBookID(a.Book).SetRevisionID(revision).SetPersonKey("subject").
		SetPersonNo("person").SetDisplayName(a.Name).SetProofRef("checked").SetState("ACTIVE").SaveX(f.ctx)
}

// works 以持锁查询的在职工作作为资料用途，核对每一家公司。
func (f entryGuard) works(t *testing.T, p *ent.HcmPerPerson) []data.ProfileUse {
	t.Helper()
	a := f.draft.Registration
	for _, company := range []string{a.Company, "branch"} {
		rev := f.revision(t, company, "entry")
		require.NoError(t, f.write(func(tx *ent.Tx) error { return f.employ(tx, p, rev, company) }))
	}
	// 复用 0025 的工作集重算。
	var uses []data.ProfileUse
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		uses, err = data.LockProfileWorks(f.ctx, tx, data.ProfileWorkQuery{Tenant: p.TenantID, Person: p.ID, At: a.At})
		return err
	}))
	require.Len(t, uses, 2)
	return uses
}

// employ 只构造合法的历史雇佣与覆盖其完整区间的主职。
func (f entryGuard) employ(tx *ent.Tx, p *ent.HcmPerPerson, revision int64, company string) error {
	a := f.draft.Registration
	job, err := tx.HcmPerEmployment.Create().SetTenantID(p.TenantID).SetOriginBookID(a.Book).SetRevisionID(revision).SetPersonID(p.ID).
		SetEmploymentNo(company).SetEmployerKey(company).SetRelationKind("FULL").SetRelationProof("checked").SetLastEventID(1).
		SetValidFrom(a.At.AddDate(-1, 0, 0)).Save(f.ctx)
	if err != nil {
		return err
	}
	// 本用例不发工号、不建立待办或执行。
	return tx.HcmPerSegment.Create().SetTenantID(p.TenantID).SetOriginBookID(a.Book).SetRevisionID(revision).SetEmploymentID(job.ID).
		SetKind("PRIMARY").SetOrgID(int64(f.draft.Store)).SetSegmentNo(company).SetValidFrom(job.ValidFrom).SetWorksiteKey(company).
		SetSiteZone("Asia/Shanghai").SetPositionKey("position").SetShareKey("share").SetFte("1").SetQuotaKey("quota").
		SetOccupancyKey(company).SetPayGroup("group").SetPayorKey(company).SetCurrency("CNY").SetProofRef("checked").Exec(f.ctx)
}

// secret 只给夹具提供合成资料行，不模拟实际加密。
func (f entryGuard) secret(person int64, item string) int64 {
	a := f.draft.Registration
	return f.db.Client.HcmPerSecret.Create().SetTenantID(int64(a.Tenant)).SetPersonID(person).SetUID(rand.Text()).SetItem(item).
		SetCommandID(a.Command).SetCipher([]byte(rand.Text())).SetKeyVersion(1).SetDigest(a.BodyDigest).SaveX(f.ctx).ID
}

// proof 对照本次修订和实际复核人，查看授权与展示事实仍由 0021 另核。
func (f entryGuard) proof(revision int64, k data.ReviewClaim) int64 {
	a := f.draft.Registration
	cmd := f.command("evidence", k.Actor)
	return f.db.Client.HcmPerEvidence.Create().SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetMemberID(k.Member).SetBindingID(k.Binding).
		SetActorKey(k.Actor).SetRevisionID(revision).SetCommandID(cmd).SetEventKey(rand.Text()).SetEdition(1).SetBasis([]byte("{}")).SetDigest(a.BodyDigest).SaveX(f.ctx).ID
}

// claim 基于当前候选和已登记的证据准备核对。
func (f entryGuard) claim(r *ent.HcmPerReview) data.ReviewClaim {
	member, binding := f.checker()
	k := data.ReviewClaim{ID: r.ID, Book: r.BookID, Expected: r.Version, Generation: r.Generation, Basis: r.BasisDigest, Member: member, Binding: binding, Actor: "other"}
	k.Proof = f.proof(r.RevisionID, k)
	return k
}

// pendingCard 先采用两公司共用的第一版，再独立建立换卡申请。
func (f entryGuard) pendingCard(t *testing.T) data.CardCommand {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	p := f.person(d.RevisionID)
	a := data.ProfileAdoption{Tenant: p.TenantID, Person: p.ID, Field: "CARD", Command: f.command("install", "operator"), At: f.draft.Registration.At,
		Uses: f.works(t, p), Secret: f.secret(p.ID, "CARD"), Revision: &d.RevisionID}
	require.NoError(t, f.write(func(tx *ent.Tx) error { _, err := data.AdoptProfile(ctx, tx, a); return err }))
	old := c.HcmPerProfile.Query().OnlyX(ctx)
	// 两次换版来自不同修订及命令。
	revision := f.revision(t, d.CompanyKey, "card")
	a.Previous, a.Expected, a.Revision, a.Secret = old.ID, old.Version, &revision, f.secret(p.ID, "CARD")
	a.Command, a.At = f.command("confirmCard", "other"), a.At.Add(time.Hour)
	r := c.HcmPerReview.Create().SetTenantID(p.TenantID).SetBookID(d.BookID).SetRevisionID(revision).SetKind("CARD").SetObjectKey("card").
		SetGeneration(1).SetState("PENDING").SetBasisDigest(d.BasisDigest).SetCommandID(f.command("request", "operator")).
		SetMemberID(d.OwnerMember).SetBindingID(d.OwnerBindingID).SetActorKey("operator").SaveX(ctx)
	return data.CardCommand{Adoption: a, Claim: f.claim(r)}
}
