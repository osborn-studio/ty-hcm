// 名册真实接口的状态边界、权限、快照和备注回读。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// rosterReady 按实际账套当天到岗，备注只能写当前主岗。
func rosterReady(t *testing.T, a *approvalEnv) object {
	t.Helper()
	saved := a.completeEntryOn(t, true, accessFixtureDay(t, time.Now(), a.book.TimeZone))
	return approvalConfirm(t, a.checker, approvalAction(a.submitEntry(t, saved), "APPROVE"))
}

// liveRoster 通过独立审批账号建立一份实际可见雇佣。
func liveRoster(t *testing.T) (*approvalEnv, object) {
	t.Helper()
	a := rosterFixture(t)
	spec := onboardFixture(t, a)
	out := rosterReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	return a, spec
}

// oneRoster 只接受一条可见记录。
func oneRoster(t *testing.T, page object) object {
	t.Helper()
	if sizeOf(page["items"]) != 1 {
		t.Fatal("预期恰有一个命中行", page["total"])
	}
	return page["items"].([]any)[0].(object)
}

// TestPERRosterViews 区分草稿、已交待入职和撤销的申请。
func TestPERRosterViews(t *testing.T) {
	a := rosterFixture(t)
	onboardFixture(t, a)
	saved := a.completeEntry(t, true)
	q := object{"day": time.Now().UTC().Format(time.DateOnly), "view": "PENDING"}
	if sizeOf(rosterQuery(t, a.reader, q)["items"]) != 0 {
		t.Fatal("草稿进入名册")
	}
	// 真实提交后才应进入待入职。
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	out := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	if oneRoster(t, rosterQuery(t, a.reader, q))["status"] != "PENDING" {
		t.Fatal("漏待入职")
	}
	withdrawRoster(t, a, q, out)
}

// withdrawRoster 撤回不再占用待入职统计。
func withdrawRoster(t *testing.T, a *approvalEnv, q, out object) {
	t.Helper()
	approvalConfirm(t, a.reader, approvalAction(out, "WITHDRAW"))
	if sizeOf(rosterQuery(t, a.reader, q)["items"]) != 0 {
		t.Fatal("撤回后仍显示待入职")
	}
	q["view"] = "HISTORY"
	if oneRoster(t, rosterQuery(t, a.reader, q))["status"] != "WITHDRAWN" {
		t.Fatal("漏历史")
	}
}

// TestPERRosterBlocked 已批准但受阻的原单没有正式人数。
func TestPERRosterBlocked(t *testing.T) {
	a := rosterFixture(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	invalidateOnboard(t, a, spec, "到岗待核")
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	page := rosterQuery(t, a.reader, object{"day": spec["arrivalDate"], "view": "PENDING"})
	if oneRoster(t, page)["status"] != "BLOCKED" || fmt.Sprint(page["people"]) == "1" {
		t.Fatal("受阻单状态错误")
	}
	noOnboard(t, a)
}

// TestPERRosterFilters 原值筛选和排序在查询数据前核准。
func TestPERRosterFilters(t *testing.T) {
	a, spec := liveRoster(t)
	day := spec["arrivalDate"].(string)
	q := object{"month": day[:7], "staffNo": "0007", "company": "co1", "personNo": "P0007", "store": "4001", "payGroup": "pay1", "relation": "full", "status": "PROBATION"}
	row := oneRoster(t, rosterQuery(t, a.reader, q))
	for _, k := range []string{"staffNo", "company", "personNo", "payGroup", "employmentNo", "segmentNo", "relation", "status"} {
		if sizeOf(rosterQuery(t, a.reader, object{"first": day, "last": day, k: "other"})["items"]) != 0 {
			t.Fatal("未筛选", k)
		}
	}
	// 姓名只有掩码权，未知列须拒绝。
	for _, bad := range []object{{"day": day, "name": "合成"}, {"day": day, "orderBy": "name"}} {
		denyRoster(t, a.reader, bad)
	}
	if row["payGroup"] != "pay1" {
		t.Fatal("工资组读取错误")
	}
	a.reader.call(t, rosterPath+"list", object{"day": day, "month": day[:7]}, 400)
	a.reader.call(t, rosterPath+"list", object{"day": day, "size": 101}, 400)
}

// TestPERRosterCounts 两份真实雇佣按人合计，并检验翻页固定顺序。
func TestPERRosterCounts(t *testing.T) {
	a, spec := liveRoster(t)
	secondOrigin(t, a, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	out := freeReady(t, a, spec, "unit2")
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	q := object{"day": spec["arrivalDate"], "grain": "PERSON"}
	page := rosterQuery(t, a.reader, q)
	if fmt.Sprint(page["people"], page["employments"], page["segments"]) != "1 2 2" {
		t.Fatal("双雇佣统计错误")
	}
	row := oneRoster(t, page)
	// 详情包括获权雇佣。
	q["snapshot"] = page["snapshot"]
	detail := a.reader.call(t, rosterPath+"detail", object{"query": q, "key": row["key"]}, 200)
	if sizeOf(detail["items"]) != 2 {
		t.Fatal("详情遗漏可见雇佣")
	}
	rosterPages(t, a, spec["arrivalDate"])
}

// rosterPages 以相同门店排序，第二页无重复且不能改筛选。
func rosterPages(t *testing.T, a *approvalEnv, day any) {
	t.Helper()
	q := object{"day": day, "grain": "EMPLOYMENT", "size": 1, "orderBy": "store"}
	page := rosterQuery(t, a.reader, q)
	q["page"] = 2
	a.reader.call(t, rosterPath+"list", q, 409)
	q["snapshot"] = page["snapshot"]
	if oneRoster(t, page)["key"] == oneRoster(t, rosterQuery(t, a.reader, q))["key"] {
		t.Fatal("翻页重复")
	}
	q["company"] = "co1"
	a.reader.call(t, rosterPath+"list", q, 409)
}

// noteInput 按原查询和当前版本写备注。
func noteInput(t *testing.T, a *approvalEnv, day any) object {
	t.Helper()
	q := object{"day": day}
	page := rosterQuery(t, a.reader, q)
	row := oneRoster(t, page)
	q["snapshot"] = page["snapshot"]
	return object{"target": object{"query": q, "key": row["key"]}, "expectedVersion": row["version"], "requestId": rand.Text(), "updateMask": "note", "note": "交接确认"}
}

// TestPERRosterNote 不写回掩码，成功更新后旧查询和旧详情失效。
func TestPERRosterNote(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	target := in["target"].(object)
	a.reader.call(t, rosterPath+"detail", target, 200)
	in["note"] = "合***"
	a.reader.call(t, rosterPath+"note", in, 400)
	in["note"] = "交接确认"
	row := a.reader.call(t, rosterPath+"note", in, 200)
	if row["note"] != "交接确认" || row["version"] != "1" || row["name"] != nil {
		t.Fatal("保存回读不符")
	}
	// 旧人和旧页都须重查。
	a.reader.call(t, rosterPath+"detail", target, 409)
	a.reader.call(t, rosterPath+"list", target["query"].(object), 409)
	readNoteAfterRestart(t, a, spec)
}

// readNoteAfterRestart 重登后还应保留正确备注。
func readNoteAfterRestart(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	restartPersonnel(t, a.reader)
	ctx := viewer.NewSystemViewerContext(t.Context())
	person := a.db.Client.HcmPerPerson.Query().OnlyX(ctx)
	row := oneRoster(t, rosterQuery(t, a.reader, object{"day": spec["arrivalDate"]}))
	if person.Note != nil || person.Version != 1 || row["note"] != "交接确认" || a.db.Client.HcmPerNote.Query().OnlyX(ctx).SecretID == nil {
		t.Fatal("重启未保留备注")
	}
	clearRoster(t, a, spec["arrivalDate"])
}

// clearRoster 空文本不能清空备注，须另行确认。
func clearRoster(t *testing.T, a *approvalEnv, day any) {
	t.Helper()
	in := noteInput(t, a, day)
	delete(in, "note")
	in["clear"] = true
	a.reader.call(t, rosterPath+"note", in, 400)
	in["confirm"] = true
	a.reader.call(t, rosterPath+"note", in, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	out := oneRoster(t, rosterQuery(t, a.reader, object{"day": day}))
	if a.db.Client.HcmPerPerson.Query().OnlyX(ctx).Note != nil || out["note"] != "" || out["version"] != "2" || a.db.Client.HcmPerNote.Query().CountX(ctx) != 2 {
		t.Fatal("清空未生效")
	}
}
