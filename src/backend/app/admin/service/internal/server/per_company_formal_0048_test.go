// 0048 跨公司调入在同一门店更换雇主，原关系关闭、新关系按接收公司独立发号和计薪。
package server_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersliceproof"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// TestPER0048FormalCompanyTransfer 空库正式入职后同店更换雇主，两侧审批和发号均走真实配置。
func TestPER0048FormalCompanyTransfer(t *testing.T) {
	a := companySetup48(t)
	before := a.segment7("PRIMARY")
	sent := a.send7(t, movePath44, a.companyMove48())
	a.apply7(t, sent)
	a.companyResult48(t, before)
}

// TestPER0048SignedCompanyTransfer 已签发工资片引用的工作主号不原地缩短，调入后另立当前片。
func TestPER0048SignedCompanyTransfer(t *testing.T) {
	a := companySetup48(t)
	until := time.Date(a.job.ValidFrom.Year(), a.job.ValidFrom.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	use := a.signedUse48(t, until)
	before := a.segment7("PRIMARY")
	sent := a.send7(t, movePath44, a.companyMove48())
	a.apply7(t, sent)
	a.companyResult48(t, before)
	a.signedUseResult48(t, use)
}

// companySetup48 两家雇主各自核准组织和单步审批，生效日为到岗次日。
func companySetup48(t *testing.T) *formalMove7 {
	return companyFrom48(t, 1)
}

// companyFrom48 只改变接收公司核准的首个待发号，不改调入工作和授权。
func companyFrom48(t *testing.T, start int) *formalMove7 {
	t.Helper()
	a := beginMove44(t, formalApplicant0037{})
	a.companyRoute48(t, start)
	a.advance7(t, 1)
	return a
}

// companyRoute48 从实际岗位和企业叶子准备双边权限，供生效及终止共用。
func (a *formalMove7) companyRoute48(t *testing.T, start int) {
	t.Helper()
	a.secondCompanyFrom48(t, start)
	// 两家雇主各有核准的组织叶子，调动范围按公司分别核对。
	a.transfer7().companyUnit15(t, 4051, "co1")
	a.transfer7().companyUnit15(t, 4052, "co2")
	a.grant44(t, a.reader, "transfer", "a")
	a.grant44(t, a.checker, "transfer_approve", "a")
	// 门店与公司叶子的授权不可互相替代，执行人也须按公司单独授权。
	for _, company := range []string{"co1", "co2"} {
		a.grant44(t, a.reader, "transfer", "org-"+company)
		a.grant44(t, a.checker, "transfer_approve", "org-"+company)
		a.grant44(t, a.officer, "transfer_execute", "org-"+company)
	}
	a.rule7(t, "transfer", "")
	a.rule48(t, "co2", "")
}

// signedUse48 为入职当月起的工作主号和待遇登记一份已签发片及其引用。
func (a *formalMove7) signedUse48(t *testing.T, until time.Time) *ent.HcmPerStaffUse {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	seg := a.segment7("PRIMARY")
	pay := db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(a.job.ID), hcmperpay.ReplacedByIsNil()).Order(ent.Asc(hcmperpay.FieldID)).FirstX(ctx)
	use := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(a.job.ID), hcmperstaffuse.Role("WORK"), hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	slice := a.signedSlice48(t, seg, a.signedBasis48(t, seg), until)
	// 签发引用锁定原待遇与工作主号，后续期间校验以该片为准。
	db.HcmPerSliceProof.Create().SetTenantID(a.job.TenantID).SetBookID(a.book.ID).SetSliceID(slice.ID).
		SetPayID(pay.ID).SetUseID(use.ID).SetRevisionID(a.job.RevisionID).SetSourceRows([]byte(`{"rows":[]}`)).
		SetBasisDigest(strings.Repeat("b", 64)).SaveX(ctx)
	return use
}

// signedSlice48 在同一事务内登记受理命令、工资批次和覆盖指定期间的签发片。
func (a *formalMove7) signedSlice48(t *testing.T, seg *ent.HcmPerSegment, basis *ent.HcmPerBasis, until time.Time) *ent.HcmPerSlice {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	bind := db.HcmPersonBinding.Query().Order(ent.Asc("id")).FirstX(ctx)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	cmd := tx.HcmCommand.Create().SetTenantID(a.job.TenantID).SetBookID(a.book.ID).SetActorKey("signed48").
		SetActionCode("PER_ISSUE").SetObjectKey(fmt.Sprint(a.job.ID)).SetRequestKey("signed48").
		SetRequestDigest(strings.Repeat("1", 64)).SetTraceID("trace48").SetOutcome("ACCEPTED").SetResultRef("result48").SaveX(ctx)
	batch := tx.HcmPerBatch.Create().SetTenantID(a.job.TenantID).SetBookID(a.book.ID).SetKind("PAYROLL").SetOwnerID(bind.UserID).
		SetBindingID(bind.ID).SetCommandID(cmd.ID).SetScopeDigest(strings.Repeat("d", 64)).SetSnapshotVersion(1).
		SetCriteria([]byte(fmt.Sprintf(`{"version":1,"first":%q,"last":%q}`, a.job.ValidFrom.Format(time.DateOnly), until.AddDate(0, 0, -1).Format(time.DateOnly)))).
		SetDigest(strings.Repeat("e", 64)).SetState("RECEIVED").SetExpiresAt(time.Now().Add(time.Hour)).SaveX(ctx)
	// 签发片沿用正式批次，只冻结指定的在职区间。
	slice := tx.HcmPerSlice.Create().SetTenantID(a.job.TenantID).SetBookID(a.book.ID).SetBatchID(batch.ID).SetOrdinal(1).
		SetSegmentID(seg.ID).SetSegmentVersion(seg.Version).SetFromDay(a.job.ValidFrom).SetUntilDay(until).
		SetPrimaryBookID(a.book.ID).SetBasisIds([]byte(fmt.Sprintf("[%d]", basis.ID))).SetSourceRef("source48").
		SetRowDigest(strings.Repeat("f", 64)).SetSnapshotRef("snapshot48").SaveX(ctx)
	ensure(t, tx.Commit())
	return slice
}

// signedBasis48 切片必须回指同段且覆盖整月的核准依据，缺失时按正式字段补一枚组织依据。
func (a *formalMove7) signedBasis48(t *testing.T, seg *ent.HcmPerSegment) *ent.HcmPerBasis {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	row, err := db.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(seg.ID), hcmperbasis.Kind("ORG"),
		hcmperbasis.ValidFromLTE(a.job.ValidFrom)).Order(ent.Asc(hcmperbasis.FieldID)).First(ctx)
	if err == nil {
		return row
	}
	if !ent.IsNotFound(err) {
		t.Fatal("读取核准依据", err)
	}
	return db.HcmPerBasis.Create().SetTenantID(seg.TenantID).SetOriginBookID(a.book.ID).SetRevisionID(a.job.RevisionID).
		SetSegmentID(seg.ID).SetKind("ORG").SetSourceKey("source48").SetObjectKey("object48").SetSourceVersion(1).
		SetEvidence("evidence48").SetFacts([]byte(`{"org":"a"}`)).SetDigest(strings.Repeat("2", 64)).
		SetProofSchema("ORG").SetValidFrom(a.job.ValidFrom).SaveX(ctx)
}

// signedUseResult48 原工作主号保留原期间并退出当前版本，当前片止于实际调入日且签发未改写。
func (a *formalMove7) signedUseResult48(t *testing.T, signed *ent.HcmPerStaffUse) {
	t.Helper()
	orig, next := a.signedUseRows48(t, signed)
	if *orig.ReplacedBy != next.RevisionID {
		t.Fatal("原工作主号未按修订退出当前版本")
	}
	ctx := a.ctx
	if a.db.Client.HcmPerSliceProof.Query().Where(hcmpersliceproof.UseID(orig.ID)).CountX(ctx) == 0 ||
		a.db.Client.HcmPerSliceProof.Query().Where(hcmpersliceproof.UseID(next.ID)).ExistX(ctx) {
		t.Fatal("签发引用被改写")
	}
}

// signedUseRows48 原行期间不变，当前片沿用原起始并止于实际调入日。
func (a *formalMove7) signedUseRows48(t *testing.T, signed *ent.HcmPerStaffUse) (*ent.HcmPerStaffUse, *ent.HcmPerStaffUse) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	orig := db.HcmPerStaffUse.GetX(ctx, signed.ID)
	if orig.ValidUntil != nil || orig.ReplacedBy == nil {
		t.Fatal("已签发工资片引用的工作主号被改期")
	}
	next := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(a.job.ID), hcmperstaffuse.Role("WORK"),
		hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	if next.ID == orig.ID || !next.ValidFrom.Equal(orig.ValidFrom) || next.ValidUntil == nil || next.ValidUntil.Format(time.DateOnly) != a.date7(1) {
		t.Fatal("工作主号未按实际截止另立当前片")
	}
	return orig, next
}

// companyMove48 同店更换雇主只选接收公司、岗位和待遇，不预填工号或状态。
func (a *formalMove7) companyMove48() object {
	q := a.action7(1)
	q["kind"] = "TRANSFER"
	q["target"] = object{"company": "co2", "objectId": "a", "position": "post2", "departmentId": "4001",
		"relation": "FULL_TIME", "payGroup": "pay2", "occupy": true, "transferType": "CROSS_COMPANY"}
	return q
}

// rule48 接收公司按自己的法人和门店发布调动规则，不能借原公司规则。
func (a *formalMove7) rule48(t *testing.T, company, receive string) {
	t.Helper()
	d := a.routeConfig11(t, "transfer", routeSteps11(receive))
	var spec object
	ensure(t, json.Unmarshal(d.Draft.Spec, &spec))
	spec["companyKey"] = company
	raw, err := json.Marshal(spec)
	ensure(t, err)
	source, err := json.Marshal([]string{company, "4001"})
	ensure(t, err)
	d.Draft.Key = "PER-MOVE-" + fmt.Sprintf("%x", sha256.Sum256(source))[:48]
	d.Draft.Spec, d.Draft.From = raw, a.today0037()
	a.confirmDraft11(t, a.maker, a.checkerHR, d)
}

// companyResult48 原关系当日关闭，新关系按接收公司号段、岗位额度和工资组合生效。
func (a *formalMove7) companyResult48(t *testing.T, before *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	old := db.HcmPerEmployment.Query().Where(hcmperemployment.ID(a.job.ID)).OnlyX(ctx)
	rows := db.HcmPerEmployment.Query().Where(hcmperemployment.PersonID(a.job.PersonID)).Order(hcmperemployment.ByValidFrom()).AllX(ctx)
	if len(rows) != 2 || rows[0].ID != old.ID || old.ExitRef == nil {
		t.Fatal("原关系未按调入关闭", len(rows))
	}
	if old.ValidUntil == nil || old.ValidUntil.Format(time.DateOnly) != a.date7(1) {
		t.Fatal("原关系截止日不符")
	}
	// 接收关系与原关系同人同日衔接，但必须另建雇佣和工号。
	next := rows[1]
	if next.EmployerKey != "co2" || next.PersonID != old.PersonID || !next.ValidFrom.Equal(*old.ValidUntil) || next.EmploymentNo == old.EmploymentNo {
		t.Fatal("接收关系未按新雇主建档")
	}
	a.companyNumber48(t, old, next)
	a.companySeat48(t, before, next)
}

// companyNumber48 原号止于调入日，接收公司从自己的号段新发工号。
func (a *formalMove7) companyNumber48(t *testing.T, old, next *ent.HcmPerEmployment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	oldID := db.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace("co1"), hcmperidentifier.Kind("STAFF"),
		hcmperidentifier.PersonID(old.PersonID)).OnlyX(ctx)
	if oldID.ValidUntil == nil || oldID.ValidUntil.Format(time.DateOnly) != a.date7(1) {
		t.Fatal("原公司工号未截止")
	}
	// 接收公司只从自己的号段发号，不能沿用原公司号码。
	type48 := db.HcmPerIdentifier.Query().Where(hcmperidentifier.Namespace("co2"), hcmperidentifier.Kind("STAFF"),
		hcmperidentifier.PersonID(old.PersonID)).OnlyX(ctx)
	if type48.ValueKey != "NT00001" || !type48.ValidFrom.Equal(next.ValidFrom) || type48.ValidUntil != nil {
		t.Fatal("接收公司未按独立号段发号", type48.ValueKey)
	}
	// 工作主号随雇佣换到接收公司并指向新号码。
	use := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(next.ID), hcmperstaffuse.Role("WORK"), hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	if use.CompanyKey != "co2" || use.IdentifierID == nil || !use.ValidFrom.Equal(next.ValidFrom) {
		t.Fatal("工作主号未切到接收公司", use.CompanyKey)
	}
}

// companySeat48 原额当日释放，接收岗位从目标公司额度独立实占并沿用原份额。
func (a *formalMove7) companySeat48(t *testing.T, before *ent.HcmPerSegment, next *ent.HcmPerEmployment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	seg := db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(next.ID), hcmpersegment.Kind("PRIMARY")).OnlyX(ctx)
	day := next.ValidFrom
	if seg.PositionKey != "post2" || !seg.ValidFrom.Equal(day) || seg.ValidUntil != nil {
		t.Fatal("接收主岗未按生效日建立")
	}
	// 原岗在调入当日释放，接收岗按目标公司额度另占。
	oldSeat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(before.ID)).OnlyX(ctx)
	if oldSeat.State != "RELEASED" || oldSeat.ValidUntil == nil || oldSeat.ValidUntil.Format(time.DateOnly) != a.date7(1) {
		t.Fatal("原岗未按调入释放")
	}
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(seg.ID), hcmperseat.State("USED")).OnlyX(ctx)
	if seat.QuotaKey != "quota2" || seat.ShareKey != oldSeat.ShareKey || !seat.ValidFrom.Equal(day) || seat.ValidUntil != nil {
		t.Fatal("接收岗未按目标公司额度实占")
	}
	a.companyPay48(t, next)
}

// companyPay48 接收公司按自己的工资组合和常规状态生效。
func (a *formalMove7) companyPay48(t *testing.T, next *ent.HcmPerEmployment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	pay := db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(next.ID)).OnlyX(ctx)
	if pay.PayGroup != "pay2" || pay.Currency != "CNY" || pay.UnitKey != "MONTH" {
		t.Fatal("接收工资未按新雇主组合生效")
	}
	status := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(next.ID), hcmperterm.Axis("STATUS")).OnlyX(ctx)
	if status.ValueKey != "REGULAR" {
		t.Fatal("接收状态不符")
	}
}
