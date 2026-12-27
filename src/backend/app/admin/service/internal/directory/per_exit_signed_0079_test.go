// 已签发工资片后月中补办离职，原片和原期间保留，只另立当前有效的工作主号。
package directory

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersliceproof"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// signedMonth79 二月已整月签发，离职按二月中的实际最后工作日补办。
const (
	signedFrom79  = "2026-02-01"
	signedUntil79 = "2026-03-01"
	exitDay79     = "2026-02-10"
)

// signedExit79 准备带全部数据库保护的隔离企业，并签发一张覆盖整个二月的原片。
func signedExit79(t *testing.T) (context.Context, *ent.Client, exitUse79) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	d, err := localdb.OpenTest(ctx, os.Getenv("PLAT_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	// 先安装正式约束和触发器，后续每次写入都按真实保护校验。
	if err = d.Prepare(ctx); err != nil {
		t.Fatal("安装保护", err)
	}
	db := d.Client
	seedBase79(ctx, db)
	f := seedSignedUse79(ctx, db)
	signSlice79(t, ctx, db)
	return ctx, db, f
}

// seedBase79 只建立签发与离职共用的企业、账套和原单依据。
func seedBase79(ctx context.Context, db *ent.Client) {
	db.Tenant.Create().SetID(1).SetName("合成企业").SetCode("syn79").SetStatus("ON").ExecX(ctx)
	db.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	db.HcmAccountEpoch.Create().SetID(1).ExecX(ctx)
	db.HcmPersonBinding.Create().SetID(1).SetUserID(1).SetPersonKey("保留人").SetBoundAt(day79("2026-01-01")).
		SetEvidenceRef("binding79").ExecX(ctx)
	db.HcmBook.Create().SetID(1).SetTenantID(1).SetCode("primary").SetName("合成账套").SetStatus("ENABLED").SetTimeZone("UTC").ExecX(ctx)
	db.OrgUnit.Create().SetID(1).SetTenantID(1).SetCode("shop79").SetName("合成门店").SetType("DEPARTMENT").SetStatus("ON").ExecX(ctx)
	db.HcmPerPolicy.Create().SetID(61).SetTenantID(1).SetValidFrom(day79("2026-01-01")).
		SetKind("APPROVAL").SetPolicyKey("pay79").SetRevisionNo(1).SetSpec([]byte(`{"pay":true}`)).SetApprovalRef("basis79").
		SetDigest(strings.Repeat("c", 64)).SetState("LEGACY").ExecX(ctx)
	db.HcmPerSecret.Create().SetID(51).SetTenantID(1).SetUID("uid79").SetItem("PAY").SetKeyVersion(1).
		SetDigest(strings.Repeat("a", 64)).ExecX(ctx)
	caseAndRevision79(ctx, db)
	seedPerson79(ctx, db)
}

// caseAndRevision79 原单与修订互相引用，必须在同一延迟校验事务内登记。
func caseAndRevision79(ctx context.Context, db *ent.Client) {
	tx, err := db.Tx(ctx)
	if err != nil {
		panic(err)
	}
	tx.HcmCase.Create().SetID(5).SetTenantID(1).SetBookID(1).SetBusinessCode("exit").SetObjectKey("case79").SetCompanyKey("company").ExecX(ctx)
	tx.HcmRevision.Create().SetID(9).SetTenantID(1).SetBookID(1).SetCaseID(5).SetRevisionNo(1).
		SetOwnerMemberID(1).SetOwnerBindingID(1).SetFormKey("exit").SetFormVersion("v1").
		SetPayload([]byte("{}")).SetApprovalState("DRAFT").ExecX(ctx)
	if err = tx.Commit(); err != nil {
		panic(err)
	}
}

// seedPerson79 人员与永久号主都按原修订登记，再建立其雇佣和待遇。
func seedPerson79(ctx context.Context, db *ent.Client) {
	db.HcmPerPerson.Create().SetID(12).SetTenantID(1).SetOriginBookID(1).SetRevisionID(9).SetPersonKey("保留人").
		SetPersonNo("0002").SetDisplayName("合成保留人").SetState("ACTIVE").SetProofRef("proof").ExecX(ctx)
	db.HcmPerStaffOwner.Create().SetID(71).SetTenantID(1).SetCompanyKey("company").SetStaffNo("0007").
		SetSubjectKey("保留人").SetRevisionID(9).SetProofKey("proof").ExecX(ctx)
}

// seedPay79 主职须完整覆盖雇佣期间，雇佣、主职和待遇在同一延迟校验事务内登记。
func seedPay79(ctx context.Context, db *ent.Client) *ent.HcmPerEmployment {
	tx, err := db.Tx(ctx)
	if err != nil {
		panic(err)
	}
	job := openJob79(ctx, tx)
	openSegment79(ctx, tx)
	openPay79(ctx, tx)
	if err = tx.Commit(); err != nil {
		panic(err)
	}
	return job
}

// openJob79 雇佣自年初开放，与主职段一起送交延迟校验。
func openJob79(ctx context.Context, tx *ent.Tx) *ent.HcmPerEmployment {
	return tx.HcmPerEmployment.Create().SetID(31).SetTenantID(1).SetOriginBookID(1).SetRevisionID(9).
		SetEmploymentNo("0009").SetPersonID(12).SetEmployerKey("company").SetRelationKind("LABOR").
		SetRelationProof("proof").SetLastEventID(4).SetValidFrom(day79("2026-01-01")).SaveX(ctx)
}

// openSegment79 主职段覆盖整个雇佣期间，只看正式字段。
func openSegment79(ctx context.Context, tx *ent.Tx) {
	tx.HcmPerSegment.Create().SetID(41).SetTenantID(1).SetOriginBookID(1).SetRevisionID(9).SetSegmentNo("segment79").
		SetEmploymentID(31).SetKind("PRIMARY").SetOrgID(1).SetWorksiteKey("shop").SetSiteZone("Asia/Shanghai").
		SetPositionKey("post").SetShareKey("share").SetFte("1").SetQuotaKey("quota").SetOccupancyKey("unit").
		SetPayGroup("组").SetPayorKey("company").SetCurrency("CNY").SetProofRef("proof").SetSeatExempt(false).
		SetValidFrom(day79("2026-01-01")).ExecX(ctx)
}

// openPay79 二月待遇自年初持续有效，签发片按原待遇行登记。
func openPay79(ctx context.Context, tx *ent.Tx) {
	tx.HcmPerPay.Create().SetID(91).SetTenantID(1).SetOriginBookID(1).SetRevisionID(9).SetEmploymentID(31).
		SetPayGroup("组").SetCurrency("CNY").SetUnitKey("unit79").SetAmountID(51).SetPolicyID(61).
		SetValidFrom(day79("2026-01-01")).ExecX(ctx)
}

// seedSignedUse79 工作主号自年初开放，工作段与人员根均按正式字段登记。
func seedSignedUse79(ctx context.Context, db *ent.Client) exitUse79 {
	job := seedPay79(ctx, db)
	db.HcmPerBasis.Create().SetID(1).SetTenantID(1).SetOriginBookID(1).SetRevisionID(9).SetSegmentID(41).
		SetKind("ORG").SetSourceKey("source79").SetObjectKey("object79").SetSourceVersion(1).SetEvidence("evidence79").
		SetFacts([]byte(`{"org":"shop"}`)).SetDigest(strings.Repeat("2", 64)).SetValidFrom(day79("2026-01-01")).ExecX(ctx)
	identity := db.HcmPerIdentifier.Create().SetID(82).SetTenantID(1).SetOriginBookID(1).SetRevisionID(9).
		SetValidFrom(day79("2026-01-01")).SetKind("STAFF").SetNamespace("company").SetSourceKey("0007").
		SetValueKey("0007").SetProofRef("proof").SetPersonID(12).SaveX(ctx)
	use := db.HcmPerStaffUse.Create().SetID(79).SetTenantID(1).SetOriginBookID(1).SetRevisionID(9).
		SetCompanyKey("company").SetPersonID(12).SetEmploymentID(31).SetOwnerID(71).SetIdentifierID(identity.ID).
		SetRole("WORK").SetValidFrom(day79("2026-01-01")).SaveX(ctx)
	return exitUse79{job: job, staff: identity, tail: use}
}

// signSlice79 通过正式签发写证函数登记二月整月原片及其工作、待遇引用。
func signSlice79(t *testing.T, ctx context.Context, db *ent.Client) {
	t.Helper()
	signBatch79(ctx, db)
	signRow79(ctx, db)
	// 原片只登记原待遇与原工作主号两条引用。
	proof := &ent.HcmPerSliceProof{TenantID: 1, BookID: 1, SliceID: 78, PayID: 91, UseID: 79, RevisionID: 9,
		SourceRows: []byte(`{"rows":[]}`), BasisDigest: strings.Repeat("b", 64)}
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = appendPayrollProofs(ctx, tx, []*ent.HcmPerSliceProof{proof}); err != nil {
		t.Fatal("签发", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal("提交签发", err)
	}
}

// signBatch79 只受理一份二月工资批次，范围为整月起止。
func signBatch79(ctx context.Context, db *ent.Client) {
	now := time.Now().UTC()
	db.HcmCommand.Create().SetID(31).SetTenantID(1).SetBookID(1).SetActorKey("actor79").SetActionCode("PER_ISSUE").
		SetObjectKey("case79").SetRequestKey("request79").SetRequestDigest(strings.Repeat("1", 64)).
		SetTraceID("trace79").SetOutcome("ACCEPTED").SetResultRef("result79").ExecX(ctx)
	db.HcmPerBatch.Create().SetID(31).SetTenantID(1).SetBookID(1).SetKind("PAYROLL").SetOwnerID(1).SetBindingID(1).
		SetCommandID(31).SetScopeDigest(strings.Repeat("d", 64)).SetSnapshotVersion(1).
		SetCriteria([]byte(`{"version":1,"first":"2026-02-01","last":"2026-02-28"}`)).
		SetDigest(strings.Repeat("e", 64)).SetState("RECEIVED").SetCreatedAt(now).SetExpiresAt(now.Add(time.Hour)).ExecX(ctx)
}

// signRow79 原片按整月登记，引用主职段原版和核准依据。
func signRow79(ctx context.Context, db *ent.Client) {
	db.HcmPerSlice.Create().SetID(78).SetTenantID(1).SetBookID(1).SetBatchID(31).SetOrdinal(1).SetSegmentID(41).
		SetSegmentVersion(1).SetFromDay(day79(signedFrom79)).SetUntilDay(day79(signedUntil79)).SetPrimaryBookID(1).
		SetBasisIds([]byte("[1]")).SetSourceRef("source79").SetRowDigest(strings.Repeat("f", 64)).
		SetSnapshotRef("snapshot79").ExecX(ctx)
}

// currentUse79 取离职后唯一仍有效的当前工作主号。
func currentUse79(t *testing.T, ctx context.Context, db *ent.Client, job int64) *ent.HcmPerStaffUse {
	t.Helper()
	return db.HcmPerStaffUse.Query().Where(hcmperstaffuse.ReplacedByIsNil(), hcmperstaffuse.Role("WORK"),
		hcmperstaffuse.EmploymentID(job)).OnlyX(ctx)
}

// day79 只生成 UTC 零时的业务日期。
func day79(day string) time.Time {
	r, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return r
}

// TestPER0079ExitSignedSlice 已签发后补办离职：原行原期间保留，另立当前片，签发仍指向原版。
func TestPER0079ExitSignedSlice(t *testing.T) {
	ctx, db, f := signedExit79(t)
	day := day79(exitDay79)
	if err := f.closeAt(t, ctx, db, day); err != nil {
		t.Fatal("已签发后补办离职", err)
	}
	orig := db.HcmPerStaffUse.GetX(ctx, f.tail.ID)
	if orig.ValidUntil != nil || orig.ReplacedBy == nil || *orig.ReplacedBy != 9 {
		t.Fatal("原行期间被改或未退出当前版本")
	}
	next := currentUse79(t, ctx, db, f.job.ID)
	if next.ValidUntil == nil || !next.ValidUntil.Equal(day) || !next.ValidFrom.Equal(orig.ValidFrom) || next.ID == orig.ID {
		t.Fatal("未按实际截止另立当前片")
	}
	// 原签发只认原版，另立片不得再挂同一条工资引用。
	proof := db.HcmPerSliceProof.Query().Where(hcmpersliceproof.UseID(orig.ID)).OnlyX(ctx)
	if proof.BasisDigest != strings.Repeat("b", 64) ||
		db.HcmPerSliceProof.Query().Where(hcmpersliceproof.UseID(next.ID)).ExistX(ctx) {
		t.Fatal("签发引用被改写")
	}
}
