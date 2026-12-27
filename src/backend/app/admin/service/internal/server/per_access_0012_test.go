// 用独立审批账号核验名册目录、实际任职范围和服务端字段用途。
package server_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// fieldRosterItems 只有另行核准的动作才带原文用途，不能借用其他角色。
func fieldRosterItems(items []object) []object {
	items = rosterItems(items)
	stores := items[0]["objects"]
	for _, action := range []string{"handle", "storeView"} {
		fields := object{}
		// 故意让负责人目录包含工资组和备注，职责上限仍应优先。
		for _, k := range []string{"staffNo", "name", "status", "store", "payGroup", "note", "card", "origin"} {
			fields[k] = []string{"read"}
		}
		profile := object{"fields": fields, "states": []string{"ACTIVE"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action,
			"name": "合成资料查看" + action, "objects": stores, "profile": profile})
	}
	return items
}

// fieldRoster 通过实际入职和直授建立审批与查阅相互独立的环境。
func fieldRoster(t *testing.T, action string) (*approvalEnv, object, object) {
	t.Helper()
	a := approvalAt(t, fieldRosterItems, "4001")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	// 审批账号本身无权访问在职名册。
	q := object{"day": spec["arrivalDate"]}
	denyRoster(t, a.checker, q)
	receipt := perDirect(t, a.fixture, a.account, action)
	return a, q, receipt
}

// TestPER0012ScopeAndRevoke 以实际门店核准的职责限制筛选、投影与失权回查。
func TestPER0012ScopeAndRevoke(t *testing.T) {
	a, q, grant := fieldRoster(t, "storeView")
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	if row["staffNo"] != "0007" || row["store"] != "4001" || row["name"] != a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).DisplayName {
		t.Fatal("真实任职的授权原文缺失")
	}
	fieldStoreHidden(t, row)
	// 空结果也不能靠筛选、排序和数量探测受限列。
	hidden := object{"day": q["day"], "payGroup": "pay1"}
	fieldClosed(t, a.checker.call(t, rosterPath+"list", hidden, 403))
	q["snapshot"] = page["snapshot"]
	fieldRevoke(t, a, grant, object{"query": q, "key": row["key"]})
}

// fieldRevoke 原会话、原快照和重新登录均不能取得撤权前的详情。
func fieldRevoke(t *testing.T, a *approvalEnv, grant, target object) {
	t.Helper()
	in := directRequest(t, a.fixture, a.account, "REVOKE")
	in["recordId"], in["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, in)
	fieldClosed(t, a.checker.call(t, rosterPath+"detail", target, 403))
	other := perLoginHTTP(t, a.checker, a.checker.login)
	fieldClosed(t, other.call(t, rosterPath+"detail", target, 403))
}

// fieldClosed 拒绝结果不能出现数量、原件、行键或历史明细。
func fieldClosed(t *testing.T, out object) {
	t.Helper()
	for _, key := range []string{"items", "snapshot", "key", "people", "segments", "employments", "total", "note", "file", "original", "name"} {
		if _, ok := out[key]; ok {
			t.Fatalf("拒绝响应泄露 %s", key)
		}
	}
}

// TestPER0012Handle 独立经办动作可以按获准工资组查阅，但不能代授备注修改。
func TestPER0012Handle(t *testing.T) {
	a, q, _ := fieldRoster(t, "handle")
	q["payGroup"] = "pay1"
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	if row["payGroup"] != "pay1" || row["caseId"] != "" || row["staffNo"] != "0007" {
		t.Fatal("经办职责未按批准用途投影")
	}
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": row["key"]}
	a.checker.call(t, rosterPath+"detail", target, 200)
	in := object{"target": target, "expectedVersion": "1", "requestId": "test", "updateMask": "note", "note": "未授权"}
	fieldClosed(t, a.checker.call(t, rosterPath+"note", in, 403))
}

// TestPER0012StoreMove 名册只计入当前授权门店中的实际任职，不信任旧行键。
func TestPER0012StoreMove(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	target := in["target"].(object)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	// 在独立库中将人员真实工作移出已授权门店。
	db.OrgUnit.Create().SetTenantID(1).SetID(4002).SetCode("S2").SetName("二店").SetType("DIVISION").ExecX(ctx)
	db.HcmPerSegment.UpdateOne(db.HcmPerSegment.Query().OnlyX(ctx)).SetOrgID(4002).ExecX(ctx)
	fieldClosed(t, a.reader.call(t, rosterPath+"detail", target, 409))
	// 重新取得的可见集合应不含移走的人员及计数。
	page := rosterQuery(t, a.reader, object{"day": spec["arrivalDate"]})
	if sizeOf(page["items"]) != 0 || page["people"] != nil && page["people"] != float64(0) {
		t.Fatal("移出门店后仍可计数")
	}
	// 即使用新快照也不得凭旧键读取或更新。
	target["query"].(object)["snapshot"] = page["snapshot"]
	fieldMissing(t, a.reader, in)
	if db.HcmPerPerson.Query().OnlyX(ctx).Version != 1 {
		t.Fatal("失去任职范围后仍写入备注")
	}
}

// fieldMissing 已经进入功能，不可见的真实键与不存在的合法形状键应同样返回。
func fieldMissing(t *testing.T, f *fixture, in object) {
	t.Helper()
	target := in["target"].(object)
	seen := f.call(t, rosterPath+"detail", target, 404)
	fieldClosed(t, f.call(t, rosterPath+"note", in, 404))
	// 将旧行换成相同格式的不存在行，比较读写错误。
	target["key"] = strings.Repeat("0", 64)
	missing := f.call(t, rosterPath+"detail", target, 404)
	fieldClosed(t, f.call(t, rosterPath+"note", in, 404))
	// 忽略每次请求独有的跟踪信息，其余拒绝内容须完全一致。
	for _, out := range []object{seen, missing} {
		fieldClosed(t, out)
		delete(out, "metadata")
	}
	if !reflect.DeepEqual(seen, missing) || seen["reason"] != "PER_NOT_FOUND" {
		t.Fatal("不可见与不存在可区分")
	}
}

// TestPER0012Alias 办理账号已归入该员工本人时，不能借人事职责改本人的备注。
func TestPER0012Alias(t *testing.T) {
	a, q, _ := fieldRoster(t, "handle")
	oneRoster(t, rosterQuery(t, a.checker, q))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	root := db.HcmPerPerson.Query().OnlyX(ctx)
	db.HcmPerPerson.Create().SetTenantID(root.TenantID).SetOriginBookID(root.OriginBookID).SetRevisionID(root.RevisionID).
		SetPersonKey("m2").SetPersonNo("P0033").SetDisplayName("合成旧名").SetProofRef("alias").
		SetState("MERGED").SetCanonicalID(root.ID).ExecX(ctx)
	page := rosterQuery(t, a.checker, q)
	if sizeOf(page["items"]) != 0 || page["people"] != nil && page["people"] != float64(0) {
		t.Fatal("办理人通过已归并的旧键看到了本人资料")
	}
	// 给同一绑定另授普通名册，旧办理职责不能补原文，也不能自办备注。
	emptySelf12(t, page)
	perDirect(t, a.fixture, a.account, "roster")
	perDirect(t, a.fixture, a.account, "note")
	verifySelf12(t, a.checker, q["day"])
}

// TestPER0012DuplicateBody 真实服务先拒绝重复字段和嵌套越界，原命令与人员均不变。
func TestPER0012DuplicateBody(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	raw, err := json.Marshal(in)
	ensure(t, err)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	count := db.HcmCommand.Query().CountX(ctx)
	// 从合法请求分别构造顶层重复、嵌套重复及额外字段。
	for _, v := range [][2]string{{`"note":`, `"note":"先写","note":`}, {`"day":`, `"day":"2025-01-01","day":`}, {`"query":`, `"salary":10,"query":`}} {
		invalid := bytes.Replace(raw, []byte(v[0]), []byte(v[1]), 1)
		if bytes.Equal(raw, invalid) {
			t.Fatal("未构造越界请求")
		}
		fieldBadBody(t, a.reader, invalid)
	}
	// 解析失败应发生在受理和人员版本更新之前。
	if db.HcmCommand.Query().CountX(ctx) != count || db.HcmPerPerson.Query().OnlyX(ctx).Version != 1 {
		t.Fatal("无效请求仍写入命令或人员")
	}
}

// fieldBadBody 保留重复键原文交给 HTTP 入口校验。
func fieldBadBody(t *testing.T, f *fixture, raw []byte) {
	t.Helper()
	req := httptest.NewRequest("POST", "/admin/v1/"+rosterPath+"note", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	if out.Code != 400 {
		t.Fatalf("无效请求期望 400 实际 %d", out.Code)
	}
}

// TestPER0012Write 当前工作上的独立备注命令单验读写用途，未来名册只能查看。
func TestPER0012Write(t *testing.T) {
	a, _ := liveRoster(t)
	today := accessFixtureDay(t, time.Now(), a.book.TimeZone)
	in := noteInput(t, a, today)
	in["note"] = "合成备注"
	saved := a.reader.call(t, rosterPath+"note", in, 200)
	// 当前有效工作允许写入一次。
	if saved["note"] != "合成备注" || saved["version"] != "2" {
		t.Fatal("获权备注未按当前主职写入")
	}
	// 次日页面可读，但不能提前写入或推进人员版本。
	day, err := time.Parse(time.DateOnly, today)
	ensure(t, err)
	future := noteInput(t, a, day.AddDate(0, 0, 1).Format(time.DateOnly))
	future["note"] = "未来备注"
	fieldClosed(t, a.reader.call(t, rosterPath+"note", future, 403))
	if a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).Version != 2 {
		t.Fatal("越权推进人员版本")
	}
}

// TestPER0012ExplicitDeny 适用拒绝必须覆盖已批准的同动作，旧详情和列表均无数量。
func TestPER0012ExplicitDeny(t *testing.T) {
	a, q, _ := fieldRoster(t, "storeView")
	page := rosterQuery(t, a.checker, q)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": oneRoster(t, page)["key"]}
	deny := directRequest(t, a.fixture, a.account, "DENY")
	deny["itemId"] = "per.storeView"
	directCommit(t, a.fixture, deny)
	fieldClosed(t, a.checker.call(t, rosterPath+"detail", target, 403))
	fieldClosed(t, a.checker.call(t, rosterPath+"list", object{"day": q["day"]}, 403))
}

// TestPER0012WorkEnd 昨天仍在展示的同一任职，办结离职后不得以旧在职视图再写。
func TestPER0012WorkEnd(t *testing.T) {
	a := rosterFixture(t)
	day, err := time.Parse(time.DateOnly, accessFixtureDay(t, time.Now(), a.book.TimeZone))
	ensure(t, err)
	yesterday := day.AddDate(0, 0, -1)
	priorRosterSample(t, a, yesterday)
	// 同一主职仍在当前账套有效，观察日起点不等于生效截止。
	in := noteInput(t, a, yesterday.Format(time.DateOnly))
	a.reader.call(t, rosterPath+"note", in, 200)
	endRosterSample(t, a, day)
	closed := noteInput(t, a, yesterday.Format(time.DateOnly))
	closed["note"] = "离职后修改"
	fieldClosed(t, a.reader.call(t, rosterPath+"note", closed, 403))
	if a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).Version != 2 {
		t.Fatal("离职后仍写入")
	}
}

// fieldStoreHidden 非可选字符串投影为空串，可选卡尾不得进入响应。
func fieldStoreHidden(t *testing.T, row object) {
	t.Helper()
	if _, ok := row["cardTail"]; ok {
		t.Fatal("负责人返回卡尾字段")
	}
	for _, key := range []string{"payGroup", "caseId", "note", "personNo", "segmentNo", "revisionNo"} {
		if row[key] != "" {
			t.Fatalf("负责人越权查看 %s", key)
		}
	}
}
