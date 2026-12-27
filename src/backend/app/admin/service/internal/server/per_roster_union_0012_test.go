// 同一行各职责分别核权，再逐列展示。只使用真实目录、授权和合成业务数据。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0012CombinedReaders 原名册与独立备注再加经办或店长，原文和受限列不能互相抹去。
func TestPER0012CombinedReaders(t *testing.T) {
	for _, first := range []string{"handle", "storeView"} {
		t.Run(first, func(t *testing.T) {
			a, q, _ := fieldRoster(t, "roster")
			material62(t, a)
			perDirect(t, a.fixture, a.account, "note")
			// 增加职责前，旧名册不显示姓名，原筛选和备注仍可用。
			q["personNo"], q["orderBy"] = "P0007", "payGroup"
			saveCombinedNote(t, a.checker, q, nil)
			perDirect(t, a.fixture, a.account, first)
			checkCombinedReaders(t, a, q)
		})
	}
}

// checkCombinedReaders 不同职责分别覆盖姓名原文和历史永久号，同一行才可同时参与两列查询。
func checkCombinedReaders(t *testing.T, a *approvalEnv, q object) {
	t.Helper()
	full := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).DisplayName
	// 旧查询在新增授权后应仍能读写。
	saveCombinedNote(t, a.checker, q, full)
	q["name"], q["orderBy"] = full, "personNo"
	row := oneRoster(t, rosterQuery(t, a.checker, q))
	if row["name"] != full || row["personNo"] != "P0007" || row["payGroup"] != "pay1" || row["note"] != "合成备注" {
		t.Fatal("同一获准行的字段或备注缺失")
	}
}

// saveCombinedNote 只对实际可见的行写备注，核验返回值也按当次各职责投影。
func saveCombinedNote(t *testing.T, f *fixture, q object, name any) {
	t.Helper()
	delete(q, "snapshot")
	page := rosterQuery(t, f, q)
	row := oneRoster(t, page)
	if row["name"] != name || row["personNo"] != "P0007" || row["payGroup"] != "pay1" || row["caseId"] == "" {
		t.Fatal("新增授权后丢失原名册字段或未放行同一行的姓名原文")
	}
	// 绑定本次真实行键和快照，再单验修改资格。
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": row["key"]}
	in := object{"target": target, "expectedVersion": row["version"], "requestId": rand.Text(), "updateMask": "note", "note": "合成备注"}
	out := f.call(t, rosterPath+"note", in, 200)
	if out["note"] != "合成备注" || out["name"] != name || out["personNo"] != "P0007" {
		t.Fatal("备注动作或返回字段随查阅职责变化")
	}
	delete(q, "snapshot")
}

// TestPER0012CombinedPage 三种查阅与两份正式雇佣同时存在时，不能放大人数或翻页重复。
func TestPER0012CombinedPage(t *testing.T) {
	a := approvalAt(t, fieldRosterItems, "4001")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	for _, action := range []string{"roster", "note", "handle", "storeView"} {
		perDirect(t, a.fixture, payrollReaderID(t, a), action)
	}
	// 同一员工再有另一公司的一份雇佣。
	secondOrigin(t, a, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	out = freeReady(t, a, spec, "unit2")
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	combinedPages(t, a, spec["arrivalDate"])
}

// combinedPages 观察筛选、去重、行序和快照是否稳定。
func combinedPages(t *testing.T, a *approvalEnv, day any) {
	t.Helper()
	q := object{"day": day, "grain": "PERSON", "orderBy": "name", "personNo": "P0007"}
	first := rosterQuery(t, a.reader, q)
	row := oneRoster(t, first)
	if fmt.Sprint(first["people"], first["employments"], first["segments"]) != "1 2 2" || row["name"] != a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).DisplayName || row["personNo"] != "P0007" {
		t.Fatal("重叠授权后统计或展示异常")
	}
	// 同一快照内重复查询，详情与列表均不能因授权重叠而重复。
	q["snapshot"] = first["snapshot"]
	detail := a.reader.call(t, rosterPath+"detail", object{"query": q, "key": row["key"]}, 200)
	if sizeOf(detail["items"]) != 2 || oneRoster(t, rosterQuery(t, a.reader, q))["key"] != row["key"] {
		t.Fatal("同一页快照下的详情、去重或行序变化")
	}
	rosterPages(t, a, day)
}

// TestPER0012CombinedUnfiltered 不带筛选也应显示同一日同一行已核准的全部字段。
func TestPER0012CombinedUnfiltered(t *testing.T) {
	a, q, _ := fieldRoster(t, "roster")
	perDirect(t, a.fixture, a.account, "storeView")
	row := oneRoster(t, rosterQuery(t, a.checker, q))
	full := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).DisplayName
	if row["name"] != full || row["personNo"] != "P0007" || row["payGroup"] != "pay1" {
		t.Fatal("同一行查阅授权只保留了一份")
	}
}

// combinedStores 发布两个动态门店并建立真实的组织期间，成员仍只在一店任职。
func combinedStores(t *testing.T) *approvalEnv {
	t.Helper()
	a := approvalAt(t, func(items []object) []object {
		items[0]["objects"].([]object)[1]["key"] = "4002"
		return fieldRosterItems(items)
	}, "4001")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	// 二店纳入独立核算后才可以授予当前目录中的第二个对象。
	(&transferEnv{termEnv: &termEnv{approvalEnv: a}}).receivingOrg(t)
	perDirect(t, a.fixture, a.account, "roster")
	return a
}

// TestPER0012CombinedDates 动作有效期可以交叠，不得将今日经办权借给明天或另一门店。
func TestPER0012CombinedDates(t *testing.T) {
	a := combinedStores(t)
	day := accessFixtureDay(t, time.Now(), a.book.TimeZone)
	start, err := time.Parse(time.DateOnly, day)
	ensure(t, err)
	// 姓名原文只给今天的一店与包含明天的二店。
	one := directRequest(t, a.fixture, a.account, "GRANT")
	one["itemId"], one["dateFrom"], one["dateTo"] = "per.handle", day, day
	directCommit(t, a.fixture, one)
	two := directRequest(t, a.fixture, a.account, "GRANT")
	two["itemId"], two["objectId"] = "per.storeView", "b"
	directCommit(t, a.fixture, two)
	// 本日原文可筛选，次日一店不再有姓名原文资格。
	full := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).DisplayName
	row := oneRoster(t, rosterQuery(t, a.checker, object{"day": day, "name": full}))
	if row["name"] != full || row["personNo"] != "P0007" {
		t.Fatal("本日重叠授权未逐字段展示")
	}
	combinedHiddenDay(t, a.checker, start.AddDate(0, 0, 1).Format(time.DateOnly), full)
}

// combinedHiddenDay 无行可用原文筛选时，命中与未命中均须从计数和排序中排除。
func combinedHiddenDay(t *testing.T, f *fixture, day, full string) {
	t.Helper()
	row := oneRoster(t, rosterQuery(t, f, object{"day": day}))
	if row["name"] != nil || row["personNo"] != "P0007" {
		t.Fatal("别日或别店的权限扩大了本行可见范围")
	}
	for _, query := range []object{{"day": day, "name": full}, {"day": day, "name": "不存在"}, {"day": day, "orderBy": "name"}} {
		page := rosterQuery(t, f, query)
		if sizeOf(page["items"]) != 0 || fmt.Sprint(page["people"], page["employments"], page["segments"], page["total"]) != "0 0 0 0" {
			t.Fatal("不可按其他授权筛选或排序无权的姓名")
		}
	}
}

// TestPER0012CombinedRoleDeny 经真实自定义角色授予姓名原文，直授名册提供其余字段，显式拒绝只阻断适用动作。
func TestPER0012CombinedRoleDeny(t *testing.T) {
	a, q, _ := fieldRoster(t, "roster")
	grantCombinedRole(t, a)
	checker := perLoginHTTP(t, a.checker, a.checker.login)
	day := accessFixtureDay(t, time.Now(), a.book.TimeZone)
	// 合成入职按 UTC 日历，角色从实际账套日开始，不能借用后一天的职责。
	if q["day"].(string) < day && oneRoster(t, rosterQuery(t, checker, q))["name"] != nil {
		t.Fatal("角色生效前即返回了姓名原文")
	}
	q["day"] = day
	full := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).DisplayName
	row := oneRoster(t, rosterQuery(t, checker, q))
	if row["name"] != full || row["personNo"] != "P0007" {
		t.Fatal("真实角色与直授没有同时对本行生效")
	}
	denyCombinedRole(t, a, q)
}

// denyCombinedRole 原姓名原文来自角色，拒绝后不得用于筛选或排序，保留原名册获准的列。
func denyCombinedRole(t *testing.T, a *approvalEnv, q object) {
	t.Helper()
	deny := directRequest(t, a.fixture, a.account, "DENY")
	deny["itemId"] = "per.storeView"
	directCommit(t, a.fixture, deny)
	checker := perLoginHTTP(t, a.checker, a.checker.login)
	row := oneRoster(t, rosterQuery(t, checker, q))
	if row["name"] != nil || row["personNo"] != "P0007" {
		t.Fatal("显式拒绝被其他职责覆盖或误伤名册")
	}
	q["orderBy"] = "name"
	fieldClosed(t, checker.call(t, rosterPath+"list", q, 403))
}

// grantCombinedRole 使用实际角色模板、限定门店与当前账号版本，独立于名册的直授。
func grantCombinedRole(t *testing.T, a *approvalEnv) {
	t.Helper()
	f := a.fixture
	create := object{"action": "CREATE", "name": "合成名册查阅", "code": "roster-test", "description": "合成角色一店"}
	role := bookRoleAction(t, f, create)
	id, store, source := c39ApproveRole(t, f, role, "per.storeView")
	bookRoleAction(t, f, object{"action": "ENABLE", "id": id, "expectedVersion": "2"})
	// 回读已核准目录版本与对象，管理员不参与名册读取。
	in := editExisting(t, f, a.account)
	allocation := editorAllocation(id, store)
	allocation["sourceVersion"], allocation["choices"] = source, []object{choice("per.storeView", store)}
	in["allocations"] = []object{allocation}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
}
