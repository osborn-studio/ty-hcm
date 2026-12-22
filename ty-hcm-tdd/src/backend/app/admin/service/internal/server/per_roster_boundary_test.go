// 使用真实双雇佣和隔离历史样本核对观察边界，不把历史样本计为离职流程验收。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
	"time"
)

// TestPERRosterHidden 双雇佣只有一家店获权时，另一关系不得出现在详情或统计。
func TestPERRosterHidden(t *testing.T) {
	a, spec := liveRoster(t)
	secondOrigin(t, a, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	out := freeReady(t, a, spec, "unit2")
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	q := object{"day": spec["arrivalDate"], "grain": "PERSON"}
	page := rosterQuery(t, a.reader, q)
	q["snapshot"] = page["snapshot"]
	target := object{"key": oneRoster(t, page)["key"], "query": q}
	// 第二份任职移到未授权组织，旧快照必须失效。
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.OrgUnit.Create().SetTenantID(1).SetID(4002).SetCode("S2").SetName("二店").SetType("DIVISION").ExecX(ctx)
	row := a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.SegmentNo(spec["segmentNo"].(string))).OnlyX(ctx)
	a.db.Client.HcmPerSegment.UpdateOne(row).SetOrgID(4002).ExecX(ctx)
	a.reader.call(t, rosterPath+"detail", target, 409)
	checkRosterHidden(t, a, spec)
}

// checkRosterHidden 正式统计、可见原单和过滤候选全部受限。
func checkRosterHidden(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	q := object{"day": spec["arrivalDate"], "grain": "PERSON"}
	page := rosterQuery(t, a.reader, q)
	q["snapshot"] = page["snapshot"]
	row := oneRoster(t, page)
	got := a.reader.call(t, rosterPath+"detail", object{"key": row["key"], "query": q}, 200)
	// 禁止通过详情或计数反查隐藏关系。
	data, err := json.Marshal(got)
	ensure(t, err)
	if strings.Contains(string(data), "co2") || strings.Contains(string(data), spec["segmentNo"].(string)) || got["employments"] != float64(1) || page["segments"] != float64(1) {
		t.Fatal("泄露不可见雇佣")
	}
	if sizeOf(rosterQuery(t, a.reader, object{"day": spec["arrivalDate"], "company": "co2"})["items"]) != 0 {
		t.Fatal("隐藏雇主可被筛选")
	}
}

// TestPERRosterExit 用隔离样本构造已经结束的雇佣，核对最后有效日和次日。
func TestPERRosterExit(t *testing.T) {
	a := rosterFixture(t)
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	day, err := time.Parse(time.DateOnly, time.Now().In(loc).Format(time.DateOnly))
	ensure(t, err)
	previous := day.AddDate(0, 0, -1)
	priorRosterSample(t, a, previous)
	endRosterSample(t, a, day)
	// 离职日按最后有效日统计，雇佣从次日起失效。
	q := object{"day": previous.Format(time.DateOnly), "view": "EXITED"}
	if oneRoster(t, rosterQuery(t, a.reader, q))["status"] != "EXITED" {
		t.Fatal("漏离职事实")
	}
	q["view"] = "HISTORY"
	oneRoster(t, rosterQuery(t, a.reader, q))
	if sizeOf(rosterQuery(t, a.reader, object{"day": day.Format(time.DateOnly)})["items"]) != 0 {
		t.Fatal("截止后仍在职")
	}
}

// endRosterSample 纯读取场景只改变隔离样本的日期与结束依据。
func endRosterSample(t *testing.T, a *approvalEnv, end time.Time) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(db.Rollback)
	db.HcmPerEmployment.Update().SetValidUntil(end).SetExitRef("approved-exit").ExecX(ctx)
	db.HcmPerSegment.Update().SetValidUntil(end).ExecX(ctx)
	db.HcmPerTerm.Update().SetValidUntil(end).ExecX(ctx)
	db.HcmPerIdentifier.Update().SetValidUntil(end).ExecX(ctx)
	// 实占与任职依据不能延伸到已结束任职以外。
	db.HcmPerSeat.Update().SetValidUntil(end).AddVersion(1).SetState("RELEASED").SetReleaseRef("approved-exit").SetReleasedAt(time.Now()).ExecX(ctx)
	db.HcmPerBasis.Update().SetValidUntil(end).ExecX(ctx)
	ensure(t, db.Commit())
}

// priorRosterSample 在批准范围内走实际的上一日入职。
func priorRosterSample(t *testing.T, a *approvalEnv, first time.Time) {
	t.Helper()
	spec := onboardFixture(t, a)
	saved := a.completeEntryOn(t, true, first.Format(time.DateOnly))
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	out := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	out = approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
}
