// 真实调动后校验跨店支援，保持分日引用、单店隔离和完整汇总。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// thirdStore 接收方有独立组织、岗位和生效核算范围。
func (a *transferEnv) thirdStore(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	parent := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	db.OrgUnit.Create().SetID(4003).SetTenantID(1).SetParentID(parent).SetCode("S3").SetName("三店").SetType("DIVISION").SaveX(ctx)
	db.Position.Create().SetTenantID(1).SetOrgUnitID(4003).SetCode("post3").SetName("支援岗位").SetStatus("ON").ExecX(ctx)
	day, start := entryOriginDay(t, a.book.TimeZone)
	db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(4003).SetParentID(int64(parent)).SetKind("STORE").SetName("三店").SetCode("S3").SetStatus("ON").
		SetApprovalID("org-S3").SetEvidence("第三家核准门店").SetActorID(1).SetValidFrom(day).SetEffectiveAt(start).SetAppliedAt(start).ExecX(ctx)
	// 核算映射与成员可见权限分别批准。
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(a.book.ID).SetOrgID(4003).SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
	a.transferGrant(t, a.userID, "secondment", "c")
	a.transferGrant(t, a.account, "secondment_approve", "c")
	a.transferGrant(t, a.userID, "roster", "b")
	a.transferGrant(t, a.userID, "roster", "c")
}

// fromSecond 乙店独立批准支援申请的适用范围。
func (a *transferEnv) fromSecond(t *testing.T) {
	t.Helper()
	a.store = "4002"
	secondOrigin(t, a.approvalEnv, "co1")
	a.store = "4001"
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	q["source"].(object)["sourceKey"] = "row-b"
	q["source"].(object)["objectId"] = "b"
	q["change"].(object)["rule"].(object)["objectId"] = "b"
	a.call(t, loanPath+"publish", q, 200)
}

// receiveThird 接收依据与派出期间不可拼接复用。
func receiveThird(spec object, key string) {
	d := spec["target"].(object)
	d["object"], d["store"], d["position"], d["worksite"] = "c", "4003", "post3", "S3"
	d["segmentNo"], d["quota"], d["occupancy"] = "third-"+key, "quota3", "approved-"+key
}

// afterTransfer 16 日从甲店转乙店，乙店有独立支援审批规则。
func afterTransfer(t *testing.T) *transferEnv {
	t.Helper()
	a := loanSetup(t)
	a.thirdStore(t)
	out := a.authorize(t, "co1", a.day)
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatal("调店失败")
	}
	a.fromSecond(t)
	return a
}

// TestPERSecondmentThreeStores 同一月查看三店仅计一个人、一雇佣、三个段。
func TestPERSecondmentThreeStores(t *testing.T) {
	a := afterTransfer(t)
	spec := a.loanSpec(t)
	receiveThird(spec, "only")
	spec["effectiveOn"], spec["last"] = a.day.AddDate(0, 0, 4).Format(time.DateOnly), a.day.AddDate(0, 0, 6).Format(time.DateOnly)
	a.loanApply(t, spec)
	q := object{"month": a.day.Format("2006-01"), "grain": "SEGMENT"}
	page := rosterQuery(t, a.reader, q)
	parts, _ := page["ftePeriods"].([]any)
	if page["people"] != float64(1) || page["employments"] != float64(1) || page["segments"] != float64(3) || len(parts) != 4 {
		t.Fatal("三店月度口径错误", page["segments"], len(parts))
	}
	// 转店日和支援始末各自切开，四个区间都只有一个原额。
	for _, part := range parts {
		if part.(object)["value"] != "1" {
			t.Fatal("重复计算份额")
		}
	}
}

// TestPERSecondmentSplit 跨调动边界须用两份分别核准的派出任职。
func TestPERSecondmentSplit(t *testing.T) {
	a := afterTransfer(t)
	left, right := a.loanSpec(t), a.loanSpec(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	first := a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.OrgID(4001)).OnlyX(ctx)
	left["store"], left["parentSegment"], left["parentOccupancy"] = "4001", first.SegmentNo, first.OccupancyKey
	left["target"].(object)["payGroup"] = first.PayGroup
	receiveThird(left, "left")
	receiveThird(right, "right")
	// 第一份不得越过 16 日切换点。
	left["effectiveOn"] = a.day.AddDate(0, 0, -2).Format(time.DateOnly)
	a.reader.call(t, loanPath+"create", a.loanSource(t, left), 409)
	left["last"] = a.day.AddDate(0, 0, -1).Format(time.DateOnly)
	a.loanApply(t, left)
	a.loanApply(t, right)
	a.splitParents(t)
}

// splitParents 两店原额按同一日界接续，不增加第三个实占。
func (a *transferEnv) splitParents(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerSegment.Query().Where(hcmpersegment.Kind("SECONDMENT")).Order(hcmpersegment.ByValidFrom()).AllX(ctx)
	if len(rows) != 2 || rows[0].ParentID == nil || rows[1].ParentID == nil || *rows[0].ParentID == *rows[1].ParentID {
		t.Fatal("父段没有独立关联")
	}
	if rows[0].ValidUntil == nil || !rows[0].ValidUntil.Equal(rows[1].ValidFrom) || db.HcmPerSeat.Query().CountX(ctx) != 2 {
		t.Fatal("支援日期不相接或重复占用")
	}
}
