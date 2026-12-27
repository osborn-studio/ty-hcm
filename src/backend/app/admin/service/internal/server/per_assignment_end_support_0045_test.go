// 提前结束支援回原店、释放兼岗占用以及派出支援未结束时不得结束兼岗的正式链路。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/per"
)

// endPolicy45 一次独立规则发布的门店、类型、编号和内容。
type endPolicy45 struct {
	store int64  // 适用门店
	sub   string // 政策子类
	key   string // 独立规则键
	spec  object // 规则内容
}

// publish45 按门店范围发布独立规则键，避免与已有岗位版本冲突。
func (a *formalMove7) publish45(t *testing.T, p endPolicy45) {
	t.Helper()
	d := a.publication11(t, "APPROVAL", p.sub, p.spec)
	p.spec["orgScope"] = []int64{p.store}
	raw, err := json.Marshal(p.spec)
	ensure(t, err)
	d.Draft.From, d.Draft.Key, d.Draft.Spec = a.today0037(), p.key, raw
	a.confirmDraft11(t, a.maker, a.checkerHR, d)
}

// postPolicies45 准备一店兼岗岗位和独立容量。
func (a *formalMove7) postPolicies45(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	pos3 := db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("post3").SetName("兼岗岗位").SetStatus("ON").SaveX(ctx)
	org1 := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyIDX(ctx)
	a.publish45(t, endPolicy45{4001, "POST", "rule-post-4001", object{"orgVersionId": org1, "positionKey": "post3", "employerKey": "co1", "departmentId": 4001,
		"quotaKey": "quota3", "positionId": pos3.ID, "locationKey": "S1", "rosterRevision": 1}})
	post3 := db.HcmPerPostVersion.Query().Where(hcmperpostversion.PositionKey("post3")).OnlyIDX(ctx)
	a.publish45(t, endPolicy45{4001, "CAPACITY", "rule-capacity-4001", object{"positionKey": "post3", "postId": post3, "quotaKey": "quota3", "rosterRevision": 1, "limit": 1}})
}

// receivePolicies45 准备二店接收岗位、核算责任和发薪组合。
func (a *formalMove7) receivePolicies45(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	a.transfer7().receivingOrg(t)
	a.grant7(t, a.reader, per.ConfigLoad, "b")
	a.grant7(t, a.checker, per.ConfigConfirm, "b")
	// 接收店使用独立规则键，不能复用原店核准版本。
	org2 := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4002)).OnlyIDX(ctx)
	pos2 := db.Position.Query().Where(position.Code("post2")).OnlyIDX(ctx)
	a.publish45(t, endPolicy45{4002, "POST", "rule-post-4002", object{"orgVersionId": org2, "positionKey": "post2", "employerKey": "co1", "departmentId": 4002,
		"quotaKey": "quota2", "positionId": pos2, "locationKey": "S2", "rosterRevision": 1}})
	d := dutyBody44("co1")
	d["worksite"] = "S2"
	a.publish45(t, endPolicy45{4002, "DUTY", "duty-co1-4002", d})
	a.publish45(t, endPolicy45{4002, "PAYROLL", "rule-payroll-4002", object{"group": "pay2", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1}})
}

// partSupportSetup45 建立一店兼岗岗位与二店接收岗位，并办成有止日的兼岗后派出支援。
func (a *formalMove7) partSupportSetup45(t *testing.T) (*ent.HcmPerSegment, *ent.HcmPerSegment) {
	t.Helper()
	a.receivePolicies45(t)
	a.postPolicies45(t)
	a.assignment7(t, true)
	a.advance7(t, 1)
	// 兼岗与支援均设原自然止日为第 7 日，便于验证提前结束和派出依赖。
	part := a.action7(1)
	part["kind"], part["targetObjectId"], part["departmentId"], part["positionKey"], part["payGroup"] = "PART_TIME", "a", "4001", "post3", "pay2"
	part["fte"], part["occupy"], part["lastDay"] = "0.25", true, a.date7(7)
	a.apply7(t, a.send7(t, postChange45, part))
	partSeg := a.segment7("PART_TIME")
	a.createSupport45(t, partSeg)
	if a.segment7("PRIMARY").ValidUntil != nil {
		t.Fatal("主岗不应被额外任职结束")
	}
	return partSeg, a.segment7("SECONDMENT")
}

// createSupport45 从兼岗派出有止日支援并走完接收与生效。
func (a *formalMove7) createSupport45(t *testing.T, partSeg *ent.HcmPerSegment) {
	t.Helper()
	support := a.action7(1)
	support["kind"], support["targetObjectId"], support["departmentId"], support["positionKey"], support["payGroup"] = "SECONDMENT", "b", "4002", "post2", "pay2"
	support["parentSegment"], support["lastDay"] = partSeg.SegmentNo, a.date7(7)
	a.apply7(t, a.transfer7().receive15(t, a.send7(t, postChange45, support)))
}

// partSeat45 读取目标兼岗当前的实占行。
func (a *formalMove7) partSeat45(t *testing.T, seg *ent.HcmPerSegment) *ent.HcmPerSeat {
	t.Helper()
	return a.db.Client.HcmPerSeat.Query().Where(hcmperseat.SegmentID(seg.ID)).OnlyX(a.ctx)
}

// assertSupportBounds45 支援提前结束的边界：早于提交、等于或晚于原止日都拒绝。
func (a *formalMove7) assertSupportBounds45(t *testing.T, seg *ent.HcmPerSegment) {
	t.Helper()
	a.reader.call(t, postEnd45, a.end45(seg.SegmentNo, a.date7(1)), 409)
	a.reader.call(t, postEnd45, a.end45(seg.SegmentNo, a.date7(7)), 409)
	a.reader.call(t, postEnd45, a.end45(seg.SegmentNo, a.date7(8)), 409)
}

// checkSupportView45 预览支援提前结束只回原止日和末日，不产生退额。
func (a *formalMove7) checkSupportView45(t *testing.T, q object) {
	t.Helper()
	view := a.previewEnd45(t, q, a.date7(7), a.date7(4))
	if view["kind"] != "SECONDMENT" || sizeOf(view["releases"]) != 0 {
		t.Fatal("支援提前结束预览错误", view)
	}
}

// assertSupportDone45 支援在所选末日结束，次日回原店且不改变兼岗编制。
func (a *formalMove7) assertSupportDone45(t *testing.T, partSeg *ent.HcmPerSegment, before *ent.HcmPerSeat) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	sup := a.segment7("SECONDMENT")
	if sup.ValidUntil == nil || sup.ValidUntil.Format(time.DateOnly) != a.date7(5) {
		t.Fatal("支援未在所选末日结束", sup.ValidUntil)
	}
	if db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(sup.ID)).CountX(ctx) != 0 {
		t.Fatal("支援另占了编制")
	}
	// 原兼岗仍按原止日占用，不能因结束支援被提前释放。
	after := db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(partSeg.ID)).OnlyX(ctx)
	p := a.segment7("PART_TIME")
	if after.State != "USED" || after.Version != before.Version || after.ValidUntil == nil || after.ValidUntil.Format(time.DateOnly) != a.date7(8) ||
		p.ValidUntil == nil || p.ValidUntil.Format(time.DateOnly) != a.date7(8) {
		t.Fatal("结束支援改动了原兼岗或占用", after.State, after.ValidUntil, p.ValidUntil)
	}
}

// endSupportEarly45 派出支援未结束时拒绝先结束兼岗，再按所选末日提前结束支援。
func (a *formalMove7) endSupportEarly45(t *testing.T, supSeg, partSeg *ent.HcmPerSegment) {
	t.Helper()
	before := a.partSeat45(t, partSeg)
	a.advance7(t, 2)
	// 兼岗仍有未结束的派出支援时，提前结束必须拒绝。
	a.reader.call(t, postEnd45, a.end45(partSeg.SegmentNo, a.date7(6)), 409)
	a.assertSupportBounds45(t, supSeg)
	q := a.end45(supSeg.SegmentNo, a.date7(4))
	a.checkSupportView45(t, q)
	// 支援提前结束在所选末日生效，次日回原店。
	sent := a.send7(t, postEnd45, q)
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.advance7(t, 4)
	got := approvalConfirm(t, a.officer, entryAction(ready, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatal("支援提前结束未生效", got["execution"], got["issue"])
	}
	a.assertSupportDone45(t, partSeg, before)
}

// endPartAfterSupport45 支援结束后兼岗可提前结束，只按所选末日次日退实际占用。
func (a *formalMove7) endPartAfterSupport45(t *testing.T, partSeg *ent.HcmPerSegment) {
	t.Helper()
	a.advance7(t, 5)
	pq := a.end45(partSeg.SegmentNo, a.date7(5))
	view := a.previewEnd45(t, pq, a.date7(7), a.date7(5))
	if view["kind"] != "PART_TIME" || sizeOf(view["releases"]) != 1 {
		t.Fatal("兼岗提前结束预览错误", view)
	}
	psent := a.send7(t, postEnd45, pq)
	pready := approvalConfirm(t, a.checker, approvalAction(psent, "APPROVE"))
	pdone := approvalConfirm(t, a.officer, entryAction(pready, "DISPATCH"))
	if pdone["execution"] != "APPLIED" {
		t.Fatal("支援结束后兼岗提前结束未生效", pdone["execution"], pdone["issue"])
	}
	a.assertPartEndAt45(t, a.date7(6), "兼岗提前结束未按末日退额")
}

// TestPER0045FormalEndSupport 支援提前结束不改主岗和兼岗，编制不变；派出支援未结束时兼岗不得先结束。
func TestPER0045FormalEndSupport(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	partSeg, supSeg := a.partSupportSetup45(t)
	a.endSupportEarly45(t, supSeg, partSeg)
	a.endPartAfterSupport45(t, partSeg)
}

// TestPER0045FormalEndOpen 没有自然止日的兼岗按所选末日结束，开放上界不编造原止日。
func TestPER0045FormalEndOpen(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	a.apply7(t, a.send7(t, postChange45, a.partInput7(true)))
	part := a.segment7("PART_TIME")
	if part.ValidUntil != nil {
		t.Fatal("无止日兼岗不应有固定止日")
	}
	a.advance7(t, 2)
	q := a.end45(part.SegmentNo, a.date7(3))
	// 开放上界只退所选末日的次日开始实际占用。
	a.assertOpenRelease45(t, a.openPreview45(t, q))
	a.advance7(t, 3)
	_, done := a.finishEnd45(t, q)
	if done["execution"] != "APPLIED" {
		t.Fatal("无止日兼岗未按所选末日结束", done["execution"], done["issue"])
	}
	a.assertPartEndAt45(t, a.date7(4), "无止日兼岗退额错误")
}

// openPreview45 核对无止日兼岗预览只投影开放退额范围。
func (a *formalMove7) openPreview45(t *testing.T, q object) []any {
	t.Helper()
	view := a.previewEnd45(t, q, "", a.date7(3))
	rels, ok := view["releases"].([]any)
	if !ok || len(rels) != 1 {
		t.Fatal("无止日预览错误", view)
	}
	return rels
}

// assertOpenRelease45 开放上界的释放末日保持空。
func (a *formalMove7) assertOpenRelease45(t *testing.T, rels []any) {
	t.Helper()
	rel := rels[0].(object)
	if rel["from"] != a.date7(4) || rel["until"] != "" {
		t.Fatal("无止日退额范围错误", rel)
	}
}

// TestPER0045FormalEndExempt 免占兼岗可以当天作为最后一天结束，原日只提前一天且不产生释放。
func TestPER0045FormalEndExempt(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: "核准的短期劳务免占"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	a.apply7(t, a.send7(t, postChange45, a.partInput7(false)))
	part := a.segment7("PART_TIME")
	if !part.SeatExempt {
		t.Fatal("兼岗未按免占生效")
	}
	// 当天作为最后一天结束，免占预览和生效都不产生退额。
	q := a.end45(part.SegmentNo, a.date7(1))
	a.exemptPreview45(t, q)
	_, done := a.finishEnd45(t, q)
	if done["execution"] != "APPLIED" {
		t.Fatal("免占兼岗未按末日结束", done["execution"], done["issue"])
	}
	a.assertExemptDone45(t, part)
}

// assertExemptDone45 免占兼岗只缩短止日，不产生任何实占行。
func (a *formalMove7) assertExemptDone45(t *testing.T, part *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	got := a.segment7("PART_TIME")
	if got.ValidUntil == nil || got.ValidUntil.Format(time.DateOnly) != a.date7(2) ||
		db.HcmPerSeat.Query().Where(hcmperseat.SegmentID(part.ID)).CountX(ctx) != 0 {
		t.Fatal("免占兼岗结束改动了止日或编制", got.ValidUntil)
	}
}

// exemptPreview45 核对免占兼岗预览不产生任何释放。
func (a *formalMove7) exemptPreview45(t *testing.T, q object) {
	t.Helper()
	view := a.previewEnd45(t, q, a.date7(2), a.date7(1))
	if sizeOf(view["releases"]) != 0 {
		t.Fatal("免占兼岗预览错误", view)
	}
}
