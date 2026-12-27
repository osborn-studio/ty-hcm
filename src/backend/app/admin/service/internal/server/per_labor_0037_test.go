// 核准劳务免占从密封发单到到岗共享原单，审批和实际任职不暴露说明。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// laborCatalog0037 本人核验、审批核看与到岗按三项独立许可办理。
func laborCatalog0037(items []object) []object {
	rows := reviewCatalog0037(slices.Clone(items))
	exec := executionItems(items)
	return append(rows, exec[len(exec)-2:]...)
}

// laborDraft0037 占用批准件中没有单位，独立发单审批才决定是否免占。
func (a *approvalEnv) laborDraft0037(t *testing.T, day string) object {
	t.Helper()
	q := draftCreate()
	q["updateMask"] = "staffNo,arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	q["data"] = object{"staffNo": "0007", "arrivalDate": day, "employerKey": "co1", "relation": "LABOR", "worksiteKey": "S1", "positionKey": "post1", "payGroup": "pay1", "quotaKey": "quota1", "occupancyKey": "occ1"}
	saved := a.reader.call(t, draftPath+"create", q, 200)
	a.policy(t, "APPROVAL", "occ1", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": a.store, "sourceKey": "row-a", "sourceVersion": "1",
		"segmentNo": saved["segmentNo"], "arrivalDate": day, "quota": "quota1", "unit": "", "share": "share1", "amount": "1", "reserve": false})
	return a.reader.call(t, draftPath+"upload", draftFile(saved, draftImage(t)), 200)
}

// supervisor0037 上级属于另一份已核准工作，不能冒用本次登记本人。
func (a *approvalEnv) supervisor0037(t *testing.T, day time.Time) data.IssuePosition {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	p := person0034(t, a, "prior-manager")
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetPersonID(p.ID).SetEmploymentNo("prior").
		SetEmployerKey("co1").SetRelationKind("full").SetRelationProof("employment").SetLastEventID(1).SetValidFrom(day).SaveX(ctx)
	// 上级在另外一个岗位任职，不改变新申请的空缺。
	seg := tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetEmploymentID(job.ID).
		SetValidFrom(day).SetKind("PRIMARY").SetSegmentNo("prior").SetOrgID(4001).
		SetWorksiteKey("S1").SetSiteZone(a.book.TimeZone).SetPositionKey("manager").SetShareKey("prior").SetFte("1").
		SetQuotaKey("prior").SetOccupancyKey("prior").SetPayGroup("pay1").SetPayorKey("co1").SetCurrency("CNY").SetProofRef("approved").SaveX(ctx)
	ensure(t, tx.Commit())
	return data.IssuePosition{Tenant: 1, Book: a.book.ID, Store: 4001, Post: db.HcmPerPostVersion.Query().OnlyIDX(ctx), Segments: []int64{seg.ID}}
}

const reason0037 = "已核准的合成劳务免占说明"

// issueLabor0037 真实发单时尚未登记永久人员，不能提前把说明记在上级名下。
func (a *approvalEnv) issueLabor0037(t *testing.T, day time.Time, draft object) *intake0035 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	rev := db.HcmRevision.Query().OnlyX(ctx)
	series0037(t, a, rev, "co1")
	rule := post0032(t, db, 4001, day)
	limit0032(db, rule, 4001, day).SetLimitCount(0).ExecX(ctx)
	f := issueInput(t, a, rev)
	pos := a.supervisor0037(t, day)
	pos.Subject = f.subject
	terms := per.IssueTerms{PayGroup: "pay1", Currency: "CNY", Unit: "元/月", NoTrial: true, Capacity: "EXEMPT", Reason: reason0037}
	terms.Arrangement = per.EntryArrangement{Company: "co1", Store: "4001", Position: "post1", Relation: "LABOR", Start: day.Format(time.DateOnly), Supervisor: "prior-manager", PayAmount: "7000"}
	// 密钥在发单、核实、审批和执行期间使用同一企业版本。
	keys := keys0034(t, "TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING", "OFFER", "EXEMPT_REASON")
	ensure(t, f.issueOffer0034(ctx, data.ManualOffer{Store: data.SecretRepo{DB: db, Keys: keys}, Position: pos, Terms: terms}))
	db.HcmPerRegistration.Update().Where(g.CaseID(rev.CaseID)).SetVerifiedRef("confirmed-person").AddVersion(1).ExecX(ctx)
	v := a.openIntake0035(t, draft)
	v.store.Keys = keys
	return v
}

// TestPER0037LaborExemption 零编制下劳务免占仍须留号、逐项核验、审批并亲验。
func TestPER0037LaborExemption(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, laborCatalog0037), "4001", "upload", "withdraw", "verify"))
	installSeat0032(t, a.fixture)
	spec := onboardFixture(t, a)
	day, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	draft := a.laborDraft0037(t, day.Format(time.DateOnly))
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	v := a.issueLabor0037(t, day, draft)
	ensure(t, v.capture0035(v.form0035(t)))
	out := v.submitted0037(t)
	// 零席不等于零号，核看与批准也不能跳步。
	if v.db.Client.HcmPerSeat.Query().ExistX(v.ctx) || v.db.Client.HcmPerNumberHold.Query().OnlyX(v.ctx).State != "RESERVED" {
		t.Fatal("免占仍预留编制或漏留工号")
	}
	v.view(t, v.checker, out)
	v.applyLabor0037(t, spec, approvalConfirm(t, v.checker, approvalAction(out, "APPROVE")))
}

// applyLabor0037 只持审批终审结果不能省去报到和核实。
func (v *intake0035) applyLabor0037(t *testing.T, spec, ap object) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	r := db.HcmRevision.GetX(ctx, v.d.RevisionID)
	spec["arrivalDate"], spec["segmentNo"], spec["revisionId"], spec["relation"] = r.BusinessDate.Format(time.DateOnly), v.draft["segmentNo"], fmt.Sprint(r.ID), "LABOR"
	v.policy(t, "APPROVAL", "entry-"+spec["segmentNo"].(string), spec)
	maker := db.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(r.OwnerMemberID), hcmdirectgrant.ItemID("per.entry")).OnlyX(ctx)
	perDirect(t, v.fixture, float64(maker.UserID), "execute")
	(&takeoverSample{approvalEnv: v.approvalEnv, before: r}).confirmArrival(t)
	out := approvalConfirm(t, v.reader, entryAction(ap, "DISPATCH"))
	if out["execution"] != "APPLIED" || db.HcmPerSeat.Query().ExistX(ctx) || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("免占到岗未按批准办理", out["execution"], out["issue"])
	}
	v.basisLabor0037(t, r)
}

// basisLabor0037 第七批回查要求受控原因属于实际本人、主岗和原核准依据。
func (v *intake0035) basisLabor0037(t *testing.T, r *ent.HcmRevision) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	seg := db.HcmPerSegment.Query().Where(s.RevisionID(r.ID)).OnlyX(ctx)
	if !seg.SeatExempt || seg.ExemptRef == nil {
		t.Fatal("未保存免占标志及原因")
	}
	secret := db.HcmPerSecret.GetX(ctx, *seg.ExemptRef)
	job := db.HcmPerEmployment.GetX(ctx, seg.EmploymentID)
	if secret.PersonID == nil || *secret.PersonID != job.PersonID || secret.Item != "EXEMPT_REASON" || secret.Cipher == nil {
		t.Fatal("未按本人密封独立原因")
	}
	v.verifyExempt0037(t, job, seg)
	// 依据只存不可读引用，不能夹入工资和说明。
	q := db.HcmPerBasis.Query().Where(b.SegmentID(seg.ID), b.Kind("QUOTA")).OnlyX(ctx)
	var fact object
	ensure(t, json.Unmarshal(q.Facts, &fact))
	_, digest := digestSpec(t, fact)
	if q.Digest != digest || fact["seatExempt"] != true || fact["exemptRef"] != float64(secret.ID) || fact["relation"] != "LABOR" || fact["segmentNo"] != seg.SegmentNo || bytes.Contains(q.Facts, []byte(reason0037)) || bytes.Contains(r.Snapshot, []byte(reason0037)) {
		t.Fatal("免占核准依据不完整或泄露说明")
	}
}

// verifyExempt0037 调动与工资回查读取本次实际落库的同一组依据。
func (v *intake0035) verifyExempt0037(t *testing.T, job *ent.HcmPerEmployment, seg *ent.HcmPerSegment) {
	t.Helper()
	rows := v.db.Client.HcmPerBasis.Query().Where(b.SegmentID(seg.ID)).AllX(v.ctx)
	if !perstore.ExemptBasis(seg, rows) {
		t.Fatal("调动无法辨认原入职核准的免占依据")
	}
	ensure(t, perstore.CheckPayrollBasis(job, seg, rows))
}
