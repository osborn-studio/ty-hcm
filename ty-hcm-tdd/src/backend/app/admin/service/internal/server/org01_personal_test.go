// 通过真实选账和本人范围 HTTP 响应核验判定快照。
package server_test

import (
	"strconv"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestORG01PersonalEmpty 有独立管理资格但没有本人授权时仍应核实账套和核算时区。
func TestORG01PersonalEmpty(t *testing.T) {
	f := bookFixture(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := f.db.Client.HcmBook.Query().OnlyX(ctx)
	f.call(t, allocationMine, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	selected := f.call(t, "books", nil, 200)["selectedId"]
	start := time.Now()
	mine := f.call(t, allocationMine, nil, 200)
	// 以独立账套事实核对真实零行，不能伪造任何办理资格。
	if sizeOf(mine["items"]) != 0 || mine["total"] != nil && mine["total"] != "0" {
		t.Fatal("本人无业务授权时应返回合法空集")
	}
	checkPersonalContext(t, mine, object{"bookId": selected, "timeZone": book.TimeZone}, start)
}

// checkPersonalContext 判定时刻必须属于此次请求，不能取账套创建时间或另一次请求。
func checkPersonalContext(t *testing.T, mine, want object, start time.Time) {
	t.Helper()
	data, ok := mine["context"].(object)
	// 验证身份、账套和时区都属于当前请求。
	if !ok || data["bookId"] != want["bookId"] || data["timeZone"] != want["timeZone"] {
		t.Fatal("响应未提供正确的选账核算上下文")
	}
	stamp, _ := data["evaluatedAt"].(string)
	at, err := time.Parse(time.RFC3339Nano, stamp)
	// 原样保留判定瞬间。
	if err != nil || at.Before(start) || at.After(time.Now()) {
		t.Fatal("核验时刻不在本次请求内")
	}
}

// TestORG01PersonalDirect 个人直授没有角色，日期和截止必须来自本人获权的同一张原单。
func TestORG01PersonalDirect(t *testing.T) {
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	grant := directRequest(t, f, id, "GRANT")
	receipt := directCommit(t, f, grant)
	a := directLogin(t, f, login)
	a.call(t, accessRoot+"use", object{"caseId": "view1"}, 200)
	mine := a.call(t, allocationMine, nil, 200)
	checkDirectDates(t, mine, grant)
	// 撤销唯一资格后本人读取和实际访问均应拒绝。
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = receipt["id"], receipt["version"]
	directCommit(t, f, revoke)
	a.call(t, allocationMine, nil, 403)
	a.call(t, accessRoot+"use", object{"caseId": "view1"}, 403)
}

// checkDirectDates 公开行不得暴露授权内部标识或增加操作。
func checkDirectDates(t *testing.T, mine, grant object) {
	t.Helper()
	if mine["total"] != "1" || sizeOf(mine["items"]) != 1 || mine["context"] == nil {
		t.Fatal("普通员工的当前范围或判定上下文丢失")
	}
	row := mine["items"].([]any)[0].(object)
	// 原单明确指定业务日，禁止按请求时钟改写。
	for _, field := range []string{"dateFrom", "dateTo", "until", "itemId", "objectId"} {
		if row[field] != grant[field] {
			t.Errorf("本人范围的 %s 与直授原件不符", field)
		}
	}
	// 明确禁止从本人范围推导可执行动作。
	for _, key := range []string{"grantId", "directId", "actions", "personKey"} {
		if _, ok := row[key]; ok {
			t.Errorf("本人范围泄露 %s", key)
		}
	}
}

// TestORG01PersonalBrokenZone 独立管理资格存在时，不能把时区故障报作合法零条。
func TestORG01PersonalBrokenZone(t *testing.T) {
	f := bookFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	book := db.HcmBook.Query().OnlyX(ctx)
	selected := f.call(t, "books", nil, 200)["selectedId"]
	// 依次破坏本次测试独占库中的时区，再重试。
	for _, zone := range []string{"Local", "Missing/City"} {
		db.HcmBook.UpdateOneID(book.ID).SetTimeZone(zone).ExecX(ctx)
		result := f.call(t, allocationMine, nil, 503)
		if result["reason"] != "PLAT_UNAVAILABLE" || result["context"] != nil || result["items"] != nil {
			t.Fatal("故障被误报为业务结果")
		}
	}
	db.HcmBook.UpdateOneID(book.ID).SetTimeZone("Asia/Kathmandu").ExecX(ctx)
	start := time.Now()
	mine := f.call(t, allocationMine, nil, 200)
	checkPersonalContext(t, mine, object{"bookId": selected, "timeZone": "Asia/Kathmandu"}, start)
}

// TestORG01PersonalMemberZone 仅凭业务资格进入的成员在核算故障恢复后仍须重新核验。
func TestORG01PersonalMemberZone(t *testing.T) {
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	a := directLogin(t, f, login)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	book := db.HcmBook.Query().OnlyX(ctx)
	// 本人没有失权，核算失败不能被解释为撤权。
	db.HcmBook.UpdateOneID(book.ID).SetTimeZone("Local").ExecX(ctx)
	a.call(t, allocationMine, nil, 503)
	db.HcmBook.UpdateOneID(book.ID).SetTimeZone(book.TimeZone).ExecX(ctx)
	if sizeOf(a.call(t, allocationMine, nil, 200)["items"]) != 1 {
		t.Fatal("恢复后未读到真实结果")
	}
}

// TestORG01PersonalSwitch 同一登录切换后只取新账日历，旧令牌与未选择的另一登录不得读取。
func TestORG01PersonalSwitch(t *testing.T) {
	f := bookFixture(t)
	approvals := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	orig := f.call(t, "books", nil, 200)["selectedId"]
	b := f.call(t, "books", bookPayload(approvals[0], "ORG01"), 200)
	// 为两本合成账建立不同日历，当前登录仍在原账。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	root, err := strconv.ParseInt(orig.(string), 10, 64)
	ensure(t, err)
	db.HcmBook.UpdateOneID(root).SetTimeZone("Asia/Kathmandu").ExecX(ctx)
	other := directLogin(t, f, f.login)
	other.call(t, allocationMine, nil, 403)
	checkBookRead(t, f, orig, "Asia/Kathmandu")
	old := *f
	f.token = f.call(t, "books/select", object{"bookId": b["id"]}, 200)["access_token"].(string)
	old.call(t, allocationMine, nil, 401)
	checkBookRead(t, f, b["id"], "Asia/Shanghai")
}

// checkBookRead 无写入的本人读请求不应产生授权、版本或成功事件。
func checkBookRead(t *testing.T, f *fixture, id any, zone string) {
	t.Helper()
	c := allocationCase{fixture: f}
	before := c.counts(t)
	start := time.Now()
	mine := f.call(t, allocationMine, nil, 200)
	checkPersonalContext(t, mine, object{"bookId": id, "timeZone": zone}, start)
	if before != c.counts(t) {
		t.Fatal("本人读取改变了业务版本、授权或成功审计")
	}
}

// TestORG01PersonalLegacy 旧装配不应携带选账投影。
func TestORG01PersonalLegacy(t *testing.T) {
	f := workspaceFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	if f.call(t, allocationMine, nil, 200)["context"] != nil {
		t.Fatal("旧装配返回了新账套上下文")
	}
}

// TestORG01PersonalPartial 单项明确拒绝不影响其他直授，查看仍须逐次另验。
func TestORG01PersonalPartial(t *testing.T) {
	f := profileFixture(t)
	catalog(t, f, "scope")
	role := enterpriseMemberRole(t, f)
	id, a := profileUser(t, f, role, "a", "m1")
	checkRoleDates(t, a)
	q := directRequest(t, f, id, "GRANT")
	q["objectId"] = "b"
	directCommit(t, f, q)
	if sizeOf(a.call(t, allocationMine, nil, 200)["items"]) != 2 {
		t.Fatal("独立角色和直授被合并")
	}
	// 一店撤权，二店仍能实际访问。
	directCommit(t, f, directRequest(t, f, id, "DENY"))
	checkDirectDates(t, a.call(t, allocationMine, nil, 200), q)
	a.call(t, accessRoot+"use", object{"caseId": "view1"}, 403)
	a.call(t, accessRoot+"use", object{"caseId": "view2"}, 200)
}

// checkRoleDates 按隔离库内唯一有效角色成员范围独立核对业务日。
func checkRoleDates(t *testing.T, a *fixture) {
	t.Helper()
	mine := a.call(t, allocationMine, nil, 200)
	if sizeOf(mine["items"]) != 1 {
		t.Fatal("预期恰好一个角色范围")
	}
	row := mine["items"].([]any)[0].(object)
	verifyRoleFact(t, a, row)
}

// verifyRoleFact 对照本次明确选择的门店，排除平台管理条件。
func verifyRoleFact(t *testing.T, a *fixture, row object) {
	t.Helper()
	rows := a.db.Client.HcmMemberScope.Query().AllX(viewer.NewSystemViewerContext(t.Context()))
	for _, sc := range rows {
		if sc.ScopeKind != "STORE" || sc.ScopeKey != row["key"] {
			continue
		}
		if row["dateFrom"] != sc.DateFrom.Format(time.DateOnly) || row["dateTo"] != sc.DateTo.Format(time.DateOnly) {
			t.Fatal("角色业务日未沿用原范围")
		}
		return
	}
	t.Fatal("缺少对应的角色门店事实")
}

// TestORG01PersonalLegacyRow 不在旧装配的真实非空结果上新增选账业务日。
func TestORG01PersonalLegacyRow(t *testing.T) {
	c := newAllocationCase(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	c.save(t, a.id, choice("view", "a"))
	a.expect(t, c.roleID, "view/a")
	mine := a.session.call(t, allocationMine, nil, 200)
	row := mine["items"].([]any)[0].(object)
	// 原装配继续保留原有字段值，新增字段只允许协议默认空值。
	if mine["context"] != nil || row["dateFrom"] != nil && row["dateFrom"] != "" || row["dateTo"] != nil && row["dateTo"] != "" {
		t.Fatal("旧装配的范围行不应新增业务日投影")
	}
}
