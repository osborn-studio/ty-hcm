// 提前结束支援回原店、释放兼岗占用以及派出支援未结束时不得结束兼岗的正式链路。
package server_test

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/per"
)

// publish45 按门店范围发布独立规则键，避免与已有岗位版本冲突。
func (a *formalMove7) publish45(t *testing.T, store int64, sub, key string, spec object) {
	t.Helper()
	d := a.publication11(t, "APPROVAL", sub, spec)
	spec["orgScope"] = []int64{store}
	raw, err := json.Marshal(spec)
	ensure(t, err)
	d.Draft.From, d.Draft.Key, d.Draft.Spec = a.today0037(), key, raw
	a.confirmDraft11(t, a.maker, a.checkerHR, d)
}

// partSupportSetup45 建立一店兼岗岗位与二店接收岗位，并办成有止日的兼岗后派出支援。
func (a *formalMove7) partSupportSetup45(t *testing.T) (object, *ent.HcmPerSegment, *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	a.transfer7().receivingOrg(t)
	a.grant7(t, a.reader, per.ConfigLoad, "b")
	a.grant7(t, a.checker, per.ConfigConfirm, "b")
	pos3 := db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("post3").SetName("兼岗岗位").SetStatus("ON").SaveX(ctx)
	org1 := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyIDX(ctx)
	org2 := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4002)).OnlyIDX(ctx)
	pos2 := db.Position.Query().Where(position.Code("post2")).OnlyIDX(ctx)
	a.publish45(t, 4001, "POST", "rule-post-4001", object{"orgVersionId": org1, "positionKey": "post3", "employerKey": "co1", "departmentId": 4001,
		"quotaKey": "quota3", "positionId": pos3.ID, "locationKey": "S1", "rosterRevision": 1})
	post3 := db.HcmPerPostVersion.Query().Where(hcmperpostversion.PositionKey("post3")).OnlyIDX(ctx)
	a.publish45(t, 4001, "CAPACITY", "rule-capacity-4001", object{"positionKey": "post3", "postId": post3, "quotaKey": "quota3", "rosterRevision": 1, "limit": 1})
	a.publish45(t, 4002, "POST", "rule-post-4002", object{"orgVersionId": org2, "positionKey": "post2", "employerKey": "co1", "departmentId": 4002,
		"quotaKey": "quota2", "positionId": pos2, "locationKey": "S2", "rosterRevision": 1})
	d := dutyBody44("co1")
	d["worksite"] = "S2"
	a.publish45(t, 4002, "DUTY", "duty-co1-4002", d)
	a.publish45(t, 4002, "PAYROLL", "rule-payroll-4002", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	a.assignment7(t, true)
	a.advance7(t, 1)
	// 兼岗与支援均设原自然止日为第 7 日，便于验证提前结束和派出依赖。
	part := a.action7(1)
	part["kind"], part["targetObjectId"], part["departmentId"], part["positionKey"], part["payGroup"] = "PART_TIME", "a", "4001", "post3", "pay2"
	part["fte"], part["occupy"], part["lastDay"] = "0.25", true, a.date7(7)
	partSent := a.send7(t, postChange45, part)
	a.apply7(t, partSent)
	partSeg := a.segment7("PART_TIME")
	main := a.segment7("PRIMARY")
	support := a.action7(1)
	support["kind"], support["targetObjectId"], support["departmentId"], support["positionKey"], support["payGroup"] = "SECONDMENT", "b", "4002", "post2", "pay2"
	support["parentSegment"], support["lastDay"] = partSeg.SegmentNo, a.date7(7)
	supSent := a.send7(t, postChange45, support)
	a.apply7(t, a.transfer7().receive15(t, supSent))
	if main.ValidUntil != nil {
		t.Fatal("主岗不应被额外任职结束")
	}
	return part, partSeg, a.segment7("SECONDMENT")
}

// TestPER0045FormalEndSupport 支援提前结束不改主岗和兼岗，编制不变；派出支援未结束时兼岗不得先结束。
func TestPER0045FormalEndSupport(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	_, partSeg, supSeg := a.partSupportSetup45(t)
	db, ctx := a.db.Client, a.ctx
	before := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(partSeg.ID)).OnlyX(ctx)
	a.advance7(t, 2)
	// 兼岗仍有未结束的派出支援时，提前结束必须拒绝。
	a.reader.call(t, postEnd45, a.end45(partSeg.SegmentNo, a.date7(6)), 409)
	// 支援提前结束的边界、预览和退额投影。
	a.reader.call(t, postEnd45, a.end45(supSeg.SegmentNo, a.date7(1)), 409)
	a.reader.call(t, postEnd45, a.end45(supSeg.SegmentNo, a.date7(7)), 409)
	a.reader.call(t, postEnd45, a.end45(supSeg.SegmentNo, a.date7(8)), 409)
	q := a.end45(supSeg.SegmentNo, a.date7(4))
	view := a.reader.call(t, postEndPreview45, q, 200)
	if view["kind"] != "SECONDMENT" || view["originalLast"] != a.date7(7) || view["lastDay"] != a.date7(4) || sizeOf(view["releases"]) != 0 {
		t.Fatal("支援提前结束预览错误", view)
	}
	sent := a.send7(t, postEnd45, q)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.advance7(t, 4)
	got := approvalConfirm(t, a.officer, entryAction(ready, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatal("支援提前结束未生效", got["execution"], got["issue"])
	}
	sup := a.segment7("SECONDMENT")
	if sup.ValidUntil == nil || sup.ValidUntil.Format("2006-01-02") != a.date7(5) {
		t.Fatal("支援未在所选末日结束", sup.ValidUntil)
	}
	if db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(sup.ID)).CountX(ctx) != 0 {
		t.Fatal("支援另占了编制")
	}
	after := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(partSeg.ID)).OnlyX(ctx)
	p := a.segment7("PART_TIME")
	if after.State != "USED" || after.Version != before.Version || after.ValidUntil == nil || after.ValidUntil.Format("2006-01-02") != a.date7(8) ||
		p.ValidUntil == nil || p.ValidUntil.Format("2006-01-02") != a.date7(8) {
		t.Fatal("结束支援改动了原兼岗或占用", after.State, after.ValidUntil, p.ValidUntil)
	}
	// 支援结束后兼岗可提前结束，只按所选末日次日退实际占用。
	a.advance7(t, 5)
	pq := a.end45(partSeg.SegmentNo, a.date7(5))
	pv := a.reader.call(t, postEndPreview45, pq, 200)
	if pv["kind"] != "PART_TIME" || pv["originalLast"] != a.date7(7) || pv["lastDay"] != a.date7(5) || sizeOf(pv["releases"]) != 1 {
		t.Fatal("兼岗提前结束预览错误", pv)
	}
	psent := a.send7(t, postEnd45, pq)
	pready := approvalConfirm(t, a.checker, approvalAction(psent, "APPROVE"))
	pdone := approvalConfirm(t, a.officer, entryAction(pready, "DISPATCH"))
	if pdone["execution"] != "APPLIED" {
		t.Fatal("支援结束后兼岗提前结束未生效", pdone["execution"], pdone["issue"])
	}
	part := a.segment7("PART_TIME")
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(ctx)
	if part.ValidUntil == nil || part.ValidUntil.Format("2006-01-02") != a.date7(6) || seat.State != "RELEASED" ||
		seat.ValidUntil == nil || seat.ValidUntil.Format("2006-01-02") != a.date7(6) {
		t.Fatal("兼岗提前结束未按末日退额", part.ValidUntil, seat.State, seat.ValidUntil)
	}
}

// TestPER0045FormalEndOpen 没有自然止日的兼岗按所选末日结束，开放上界不编造原止日。
func TestPER0045FormalEndOpen(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	sent := a.send7(t, postChange45, a.partInput7(true))
	a.apply7(t, sent)
	part := a.segment7("PART_TIME")
	if part.ValidUntil != nil {
		t.Fatal("无止日兼岗不应有固定止日")
	}
	a.advance7(t, 2)
	q := a.end45(part.SegmentNo, a.date7(3))
	view := a.reader.call(t, postEndPreview45, q, 200)
	rels := view["releases"].([]any)
	// 开放上界只退所选末日的次日开始实际占用。
	if view["originalLast"] != "" || view["lastDay"] != a.date7(3) || len(rels) != 1 {
		t.Fatal("无止日预览错误", view)
	}
	rel := rels[0].(object)
	if rel["from"] != a.date7(4) || rel["until"] != "" {
		t.Fatal("无止日退额范围错误", rel)
	}
	a.advance7(t, 3)
	sentEnd := a.send7(t, postEnd45, q)
	ready := approvalConfirm(t, a.checker, approvalAction(sentEnd, "APPROVE"))
	done := approvalConfirm(t, a.officer, entryAction(ready, "DISPATCH"))
	if done["execution"] != "APPLIED" {
		t.Fatal("无止日兼岗未按所选末日结束", done["execution"], done["issue"])
	}
	db, ctx := a.db.Client, a.ctx
	got := a.segment7("PART_TIME")
	seat := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).OnlyX(ctx)
	if got.ValidUntil == nil || got.ValidUntil.Format("2006-01-02") != a.date7(4) || seat.State != "RELEASED" ||
		seat.ValidUntil == nil || seat.ValidUntil.Format("2006-01-02") != a.date7(4) {
		t.Fatal("无止日兼岗退额错误", got.ValidUntil, seat.State, seat.ValidUntil)
	}
}

// TestPER0045FormalEndExempt 免占兼岗可以当天作为最后一天结束，原日只提前一天且不产生释放。
func TestPER0045FormalEndExempt(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: "核准的短期劳务免占"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	partSent := a.send7(t, postChange45, a.partInput7(false))
	a.apply7(t, partSent)
	part := a.segment7("PART_TIME")
	if part.SeatExempt != true {
		t.Fatal("兼岗未按免占生效")
	}
	q := a.end45(part.SegmentNo, a.date7(1))
	view := a.reader.call(t, postEndPreview45, q, 200)
	if view["originalLast"] != a.date7(2) || view["lastDay"] != a.date7(1) || sizeOf(view["releases"]) != 0 {
		t.Fatal("免占兼岗预览错误", view)
	}
	sent := a.send7(t, postEnd45, q)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	done := approvalConfirm(t, a.officer, entryAction(ready, "DISPATCH"))
	if done["execution"] != "APPLIED" {
		t.Fatal("免占兼岗未按末日结束", done["execution"], done["issue"])
	}
	db, ctx := a.db.Client, a.ctx
	got := a.segment7("PART_TIME")
	if got.ValidUntil == nil || got.ValidUntil.Format("2006-01-02") != a.date7(2) ||
		db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).CountX(ctx) != 0 {
		t.Fatal("免占兼岗结束改动了止日或编制", got.ValidUntil)
	}
}
