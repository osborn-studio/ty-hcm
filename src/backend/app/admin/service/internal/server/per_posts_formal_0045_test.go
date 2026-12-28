// 同店兼岗独立占用和跨店支援沿用父额都通过正式审批，不制作已批准的岗位凭证。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// post7 组织和岗位主档先就绪，岗位版本与可用额度由准备和核准两人分别办理。
func (a *formalMove7) post7(t *testing.T, store int64, capacity bool) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	if store == 4001 {
		db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("post2").SetName("补充岗位").SetStatus("ON").ExecX(ctx)
	} else {
		a.transfer7().receivingOrg(t)
		a.grant7(t, a.reader, per.ConfigLoad, "b")
		a.grant7(t, a.checker, per.ConfigConfirm, "b")
	}
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(store)).OnlyIDX(ctx)
	pos := db.Position.Query().Where(position.Code("post2")).OnlyIDX(ctx)
	// 实际部门来自本次核准的岗位。
	a.publish7(t, store, "POST", object{"orgVersionId": org, "positionKey": "post2", "employerKey": "co1", "departmentId": store, "quotaKey": "quota2", "positionId": pos, "locationKey": fmt.Sprint("S", store-4000), "rosterRevision": 1})
	if capacity {
		a.capacity7(t, store, 1)
	}
}

// capacity7 按本次岗位核准实际容量，包含正式核准的零空缺。
func (a *formalMove7) capacity7(t *testing.T, store int64, limit int) {
	t.Helper()
	id := a.db.Client.HcmPerPostVersion.Query().Where(hcmperpostversion.PositionKey("post2")).OnlyIDX(a.ctx)
	a.publish7(t, store, "CAPACITY", object{"positionKey": "post2", "postId": id, "quotaKey": "quota2", "rosterRevision": 1, "limit": limit})
}

// publish7 明确本版本的生效范围，避免复用一店主岗编号。
func (a *formalMove7) publish7(t *testing.T, store int64, sub string, spec object) {
	t.Helper()
	d := a.publication11(t, "APPROVAL", sub, spec)
	spec["orgScope"] = []int64{store}
	raw, err := json.Marshal(spec)
	ensure(t, err)
	d.Draft.From, d.Draft.Key, d.Draft.Spec = a.today0037(), "other-"+sub, raw
	// 正式责任与发薪组合的业务键独立，不能复用一店已核准的责任。
	if sub == "DUTY" {
		d.Draft.Key = fmt.Sprint("duty-co1-", store)
	}
	a.confirmDraft11(t, a.maker, a.checkerHR, d)
}

// transfer7 只借用接收店组织和接收结果断言。
func (a *formalMove7) transfer7() *transferEnv {
	return &transferEnv{termEnv: &termEnv{approvalEnv: a.approvalEnv}}
}

// assignment7 同店只设终审，跨店还需接收店确认，接收人有独立审批资格。
func (a *formalMove7) assignment7(t *testing.T, receive bool) {
	t.Helper()
	a.grant7(t, a.reader, "secondment", "a")
	a.grant7(t, a.checker, "secondment_approve", "a")
	a.grant7(t, a.checker, "secondment_return", "a")
	if !receive {
		a.rule7(t, "secondment", "")
		return
	}
	// 由两店分别授权接收、终审和执行。
	a.grant7(t, a.reader, "secondment", "b")
	a.grant7(t, a.checker, "secondment_receive", "b")
	a.grant7(t, a.checker, "secondment_approve", "b")
	a.grant7(t, a.officer, "secondment_execute", "b")
	a.rule7(t, "secondment", "m2")
}

// segment7 定位本次实际入职的任职，排除启用名单里的既有工作。
func (a *formalMove7) segment7(kind string) *ent.HcmPerSegment {
	return a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(a.job.ID), hcmpersegment.Kind(kind)).OnlyX(a.ctx)
}

// part7 明确选择免占和截止日，或独立占编且不设置截止日。
func (a *formalMove7) part7(t *testing.T, occupy bool) object {
	t.Helper()
	return a.send7(t, postChange45, a.partInput7(occupy))
}

// partInput7 只传申请人选定的同店兼岗资料，任职及占用号由受理生成。
func (a *formalMove7) partInput7(occupy bool) object {
	q := a.action7(1)
	q["kind"], q["targetObjectId"], q["departmentId"], q["positionKey"], q["payGroup"] = "PART_TIME", "a", "4001", "post2", "pay2"
	q["fte"], q["occupy"] = "0.25", occupy
	if !occupy {
		q["exemptReason"], q["lastDay"] = "核准的短期服务免占", a.date7(2)
	}
	return q
}

// TestPER0045FormalPart 同店只终审，兼岗生效不关闭原主岗，也不另建工作。
func TestPER0045FormalPart(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	before := a.segment7("PRIMARY")
	sent := a.part7(t, true)
	db, ctx := a.db.Client, a.ctx
	if db.HcmPerSeat.Query().Where(hcmperseat.State("HELD"), hcmperseat.QuotaKey("quota2")).CountX(ctx) != 1 || db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(a.job.ID)).CountX(ctx) != 1 {
		t.Fatal("送审未单独预占或提前开岗")
	}
	// 重放后仍只有一份实占，主段保持不变。
	a.apply7(t, sent)
	other := a.segment7("PART_TIME")
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(other.ID)).OnlyX(ctx)
	if p := a.segment7("PRIMARY"); p.ID != before.ID || p.ValidUntil != nil || other.ParentID != nil || other.Fte != "0.25" || other.ValidUntil != nil || seat.State != "USED" || seat.ValidUntil != nil || seat.QuotaKey != "quota2" || !seat.ValidFrom.Equal(other.ValidFrom) {
		t.Fatal("主段或兼职份额、占用错误")
	}
}

// TestPER0045FormalSupport 接收岗没有新额度，支援必须沿用父段实占。
func TestPER0045FormalSupport(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4002, false)
	d := dutyBody44("co1")
	d["worksite"] = "S2"
	a.publish7(t, 4002, "DUTY", d)
	a.publish7(t, 4002, "PAYROLL", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	a.assignment7(t, true)
	a.advance7(t, 1)
	// 不能由客户端另报份额或名额。
	main := a.segment7("PRIMARY")
	q := a.action7(1)
	q["kind"], q["targetObjectId"], q["positionKey"], q["departmentId"], q["payGroup"] = "SECONDMENT", "b", "post2", "4002", "pay2"
	q["parentSegment"], q["lastDay"], q["fte"] = main.SegmentNo, a.date7(2), "1"
	a.reader.call(t, postChange45, q, 400)
	delete(q, "fte")
	sent := a.send7(t, postChange45, q)
	a.apply7(t, a.transfer7().receive15(t, sent))
	a.support7(t, main)
}

// support7 查看已落库的父段、原额和核准份额，派出期间使用含末日口径。
func (a *formalMove7) support7(t *testing.T, main *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	child := a.segment7("SECONDMENT")
	if child.ParentID == nil || *child.ParentID != main.ID || child.OrgID != 4002 || child.ValidUntil == nil || child.ValidUntil.Format(time.DateOnly) != a.date7(3) || a.segment7("PRIMARY").ValidUntil != nil {
		t.Fatal("派出父段或期间错误")
	}
	// 按两段查询，只有原段有占用。
	row := db.HcmPerSeat.Query().Where(hcmperseat.SegmentIDIn(main.ID, child.ID)).OnlyX(ctx)
	b := db.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(child.ID), hcmperbasis.Kind("QUOTA")).OnlyX(ctx)
	var p perstore.TermProof
	ensure(t, json.Unmarshal(b.Facts, &p))
	if *row.SegmentID != main.ID || row.State != "USED" || row.ValidUntil != nil || p.ParentSegment != main.SegmentNo || p.ParentOccupancy != row.OccupancyKey || p.Share != main.ShareKey || p.Amount != main.Fte {
		t.Fatal("未保留派出份额和原占用证明")
	}
}
