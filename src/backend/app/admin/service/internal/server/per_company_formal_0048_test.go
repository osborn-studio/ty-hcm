// 0048 跨公司调入在同一门店更换雇主，原关系关闭、新关系按接收公司独立发号和计薪。
package server_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// TestPER0048FormalCompanyTransfer 空库正式入职后同店更换雇主，两侧审批和发号均走真实配置。
func TestPER0048FormalCompanyTransfer(t *testing.T) {
	a := beginMove44(t, formalApplicant0037{})
	a.secondCompany0037(t)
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
	// 生效日为到岗次日，原关系当日截止。
	a.advance7(t, 1)
	before := a.segment7("PRIMARY")
	sent := a.send7(t, movePath44, a.companyMove48())
	a.apply7(t, sent)
	a.companyResult48(t, before)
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
