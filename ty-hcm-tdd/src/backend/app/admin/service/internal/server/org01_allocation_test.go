// 授权候选沿用管理员的已选账套与同一快照，不扩展目标范围。
package server_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestORG01AllocationRole 只读角色不能携带成员信息，时间和角色上限同源。
func TestORG01AllocationRole(t *testing.T) {
	f := profileFixture(t)
	c := allocationCase{fixture: f, roleID: enterpriseMemberRole(t, f)}
	selected := f.call(t, "books", nil, 200)["selectedId"]
	before := c.counts(t)
	start := time.Now()
	view := f.call(t, c.path(0), nil, 200)
	checkPersonalContext(t, view, object{"bookId": selected, "timeZone": "Asia/Shanghai"}, start)
	// 保留原角色、版本与受限候选。
	if view["roleName"] != "排班核对员" || view["sourceVersion"] != "v1" || view["guardVersion"] == nil || sizeOf(view["items"]) != 3 {
		t.Fatal("原有角色候选与核准目录不一致")
	}
	// 空目标不可生成成员级事实。
	if view["userId"] != nil && view["userId"] != float64(0) || view["assigned"] == true || before != c.counts(t) {
		t.Fatal("未指定成员时泄露成员信息或写入业务事实")
	}
}

// TestORG01AllocationMember 完整核对原装配与选账装配的成员响应。
func TestORG01AllocationMember(t *testing.T) {
	f := profileFixture(t)
	catalog(t, f, "scope")
	c := allocationCase{fixture: f, roleID: enterpriseMemberRole(t, f)}
	id, user := profileUser(t, f, c.roleID, "a", "m1")
	path := c.path(uint32(id.(float64)))
	rejectedAllocation(t, user, path, 403)
	before := c.counts(t)
	start := time.Now()
	v := f.call(t, path, nil, 200)
	checkPersonalContext(t, v, object{"bookId": "1", "timeZone": "Asia/Shanghai"}, start)
	assertSelection(t, v, "view", "a")
	// 保证读取没有产生成功事件。
	if before != c.counts(t) || v["assigned"] != true || v["userId"] != id {
		t.Fatal("分配身份或业务事实改变")
	}
	// 让原装配在同一组事实上重登核对。
	verifyAllocationBaseline(t, f, path, v)
}

// verifyAllocationBaseline 原字段含对象、日期、版本与上限，逐值比较。
func verifyAllocationBaseline(t *testing.T, f *fixture, path string, v object) {
	old := *f
	old.restart()
	old.token = old.call(t, "login", old.login, 200)["access_token"].(string)
	original := old.call(t, path, nil, 200)
	// 旧装配不能填新字段。
	if original["context"] != nil {
		t.Fatal("旧装配意外填入核验快照")
	}
	delete(v, "context")
	delete(original, "context")
	// 只排除新增字段，所有原字段必须相同。
	if !reflect.DeepEqual(v, original) {
		t.Fatal("原字段在相同授权下不一致")
	}
}

// rejectedAllocation 拒绝时不返回任何候选或时区。
func rejectedAllocation(t *testing.T, f *fixture, path string, status int) {
	t.Helper()
	body := f.call(t, path, nil, status)
	// 逐项检查不可见字段。
	for _, field := range []string{"context", "items", "roleName", "userId", "timeZone"} {
		if body[field] != nil {
			t.Fatalf("拒绝时泄露 %s", field)
		}
	}
}

// TestORG01AllocationHidden 只有全企业管理人可以重查本账套无分配依据的新成员。
func TestORG01AllocationHidden(t *testing.T) {
	f := bookFixture(t)
	approvals := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	c.publish(t)
	c.roleID = enterpriseMemberRole(t, f)
	id := unassignedAccount(t, f)
	// 增开第二账后，同一目标须在全企业授权下重新确认。
	b := f.call(t, "books", bookPayload(approvals[0], "ORG02"), 200)
	checkSharedAllocation(t, &c, id, b)
}

// checkSharedAllocation 受限经办人不得借助企业重查取得非本账成员。
func checkSharedAllocation(t *testing.T, c *allocationCase, id uint32, b object) {
	f := c.fixture
	checkInitialAllocation(t, c, id)
	// 当前分账只能读本账，不能重查企业成员。
	f.token = f.call(t, "books/select", object{"bookId": b["id"]}, 200)["access_token"].(string)
	c.source["bookId"] = b["id"]
	c.publish(t)
	rejectedAllocation(t, f, c.path(id), 404)
	c.call(t, c.path(0), nil, 200)
	f.token = f.call(t, "books/select", object{"bookId": "1"}, 200)["access_token"].(string)
	c.source["bookId"] = "1"
	c.publish(t)
	// 增加当前经办人没有资格的第三账，收紧企业授权。
	ctx := viewer.NewSystemViewerContext(t.Context())
	f.db.Client.HcmBook.Create().SetTenantID(1).SetCode("C").SetName("第三账").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(ctx)
	rejectedAllocation(t, f, c.path(id), 404)
	c.call(t, c.path(0), nil, 200)
}

// TestORG01AllocationDenied 原鉴权、目标隐藏和目录限制优先。
func TestORG01AllocationDenied(t *testing.T) {
	f := templateFixture(t)
	c := allocationCase{fixture: f, roleID: enterpriseMemberRole(t, f)}
	rejectedAllocation(t, f, allocationPath+"?roleId=0", 400)
	rejectedAllocation(t, f, allocationPath+"?roleId=424242", 404)
	rejectedAllocation(t, f, c.path(424242), 404)
	// 核准目录与实际账套不一致时不可转授。
	c.source = c.storeCatalog(t)
	c.source["bookId"] = "9007199254740993"
	c.publish(t)
	rejectedAllocation(t, f, c.path(0), 403)
	// 失去当前管理资格独立复验。
	c.source["bookId"] = "1"
	c.publish(t)
	f.db.Client.HcmMemberScope.Update().SetRevokedAt(time.Now().UTC()).ExecX(viewer.NewSystemViewerContext(t.Context()))
	rejectedAllocation(t, f, c.path(0), 403)
}

// TestORG01AllocationCalendar 有效非整点偏移按原名，失去核验依据不可返回时区和候选。
func TestORG01AllocationCalendar(t *testing.T) {
	f := templateFixture(t)
	c := allocationCase{fixture: f, roleID: enterpriseMemberRole(t, f)}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	db.HcmBook.Update().SetTimeZone("Asia/Kathmandu").ExecX(ctx)
	start := time.Now()
	v := c.call(t, c.path(0), nil, 200)
	checkPersonalContext(t, v, object{"bookId": "1", "timeZone": "Asia/Kathmandu"}, start)
	// 当前管理员以账套日历判定，原资格核验失败即拒绝。
	db.HcmBook.Update().SetTimeZone("Local").ExecX(ctx)
	rejectedAllocation(t, f, c.path(0), 403)
}

// checkInitialAllocation 直接验证原单账查询无结果，完整企业经办人能受控重查。
func checkInitialAllocation(t *testing.T, c *allocationCase, id uint32) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	scope := accountdirectory.Scope{TenantID: 1, BookID: 1, At: time.Now()}
	_, err := accountdirectory.One(ctx, c.db.Client, scope, id)
	if !errors.Is(err, accountdirectory.ErrNotFound) {
		t.Fatal("该样本已有本账归属，无法验证企业重查")
	}
	// 原选择为初始账，已经管辖全部启用账套。
	start := time.Now()
	view := c.call(t, c.path(id), nil, 200)
	checkPersonalContext(t, view, object{"bookId": "1", "timeZone": "Asia/Shanghai"}, start)
}

// unassignedAccount 企业成员已绑定但未曾归属任一账套。
func unassignedAccount(t *testing.T, f *fixture) uint32 {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	user := db.User.Create().SetTenantID(1).SetUsername("candidate").SetRealname("待分配").SetStatus("NORMAL").SaveX(ctx)
	db.Membership.Create().SetTenantID(1).SetUserID(user.ID).SetIsPrimary(true).SetStatus("ACTIVE").ExecX(ctx)
	// 仅产生企业身份事实，不创建任何办理权限。
	db.HcmAccountEpoch.Create().SetID(int64(user.ID)).ExecX(ctx)
	db.HcmPersonBinding.Create().SetUserID(int64(user.ID)).SetPersonKey("m1").SetBoundAt(time.Now().Add(-time.Minute)).SetEvidenceRef("synthetic").ExecX(ctx)
	return user.ID
}

// TestORG01AllocationLimits 两事项取较早的有效上限，人员更早结束时继续收紧。
func TestORG01AllocationLimits(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	c := allocationCase{fixture: f, roleID: enterpriseMemberRole(t, f)}
	first, second := templateRule(), templateRule()
	end := time.Now().UTC().Truncate(time.Second).Add(3 * time.Hour)
	second["itemId"], second["until"] = "review", end.Format(time.RFC3339)
	f.approveTemplate(t, templateRequest(f.roleView(t, c.roleID), "EDIT", []object{first, second}))
	// 每项自身的截止不受另一项缩短。
	uid := uint32(id.(float64))
	view := f.call(t, c.path(uid), nil, 200)
	checkCandidateLimits(t, view, first, second)
	checkAllocationPeriod(t, &c, uid, end)
}

// checkCandidateLimits 对照模板原单和单项上限，不从多个事项拼接对象。
func checkCandidateLimits(t *testing.T, v, first, second object) {
	seen := map[string]bool{}
	// 每个候选与该事项原单对照。
	for _, entry := range v["items"].([]any) {
		row := entry.(object)
		key := row["id"].(string)
		rule := map[string]object{"view": first, "review": second}[key]
		// 每项各有独立期限，同一门店也不可混用。
		if rule == nil || row["until"] != rule["until"] || row["usable"] != true || sizeOf(row["limit"]) != 2 {
			t.Fatal("事项上限或对象不完整")
		}
		seen[key] = true
	}
	// 两项均须成功核对。
	if len(seen) != 2 {
		t.Fatal("候选事项丢失")
	}
}

// checkAllocationPeriod 明确截止、恰至上限、超上限和无交集。
func checkAllocationPeriod(t *testing.T, c *allocationCase, id uint32, end time.Time) {
	req := c.input(t, id, choice("view", "a"), choice("review", "a"))
	before := c.counts(t)
	// 明确短期限和恰至最早截止均可预演。
	for _, limit := range []time.Time{end.Add(-time.Hour), end} {
		req["until"] = limit.Format(time.RFC3339)
		c.call(t, allocationPreview, req, 200)
	}
	// 先压测事项上限，再单独压测成员期限。
	req["until"] = end.Add(time.Second).Format(time.RFC3339)
	c.call(t, allocationPreview, req, 400)
	checkAccountEnd(t, c, id, req)
	if c.counts(t) != before {
		t.Fatal("只读和预览写入事实")
	}
}

// checkAccountEnd 成员到期早于事项，缺截止或无交集同样拒绝。
func checkAccountEnd(t *testing.T, c *allocationCase, id uint32, req object) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	end := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	c.db.Client.Membership.Update().Where(membership.UserID(id)).SetEndAt(end).ExecX(ctx)
	// 目标到期边界与空截止。
	req["until"] = end.Format(time.RFC3339)
	c.call(t, allocationPreview, req, 200)
	// 拒绝缺失与超出成员结束的期限。
	for _, bad := range []string{"", end.Add(time.Second).Format(time.RFC3339)} {
		req["until"] = bad
		c.call(t, allocationPreview, req, 400)
	}
	req["from"], req["until"] = end.Format(time.RFC3339), end.Format(time.RFC3339)
	c.call(t, allocationPreview, req, 400)
}

// TestORG01AllocationGroup 两个展示名相同的候选按稳定键和工资组核对。
func TestORG01AllocationGroup(t *testing.T) {
	f := templateFixture(t)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	stores := c.source["items"].([]object)[0]["objects"].([]object)
	stores[0]["name"], stores[1]["name"] = "同名店", "同名店"
	stores[0]["group"], stores[1]["group"] = "day", "night"
	c.publish(t)
	c.roleID = enterpriseMemberRole(t, f)
	// 一个对象的组改变后不能继续匹配原上限。
	assertSelection(t, c.call(t, c.path(0), nil, 200), "view", "a", "b")
	stores[0]["group"] = "night"
	c.publish(t)
	assertSelection(t, c.call(t, c.path(0), nil, 200), "view", "b")
	checkAllocationRevision(t, &c)
}

// checkAllocationRevision 目录切版后旧上限不再提供可转授对象。
func checkAllocationRevision(t *testing.T, c *allocationCase) {
	c.source["version"] = "v2"
	c.publish(t)
	v := c.call(t, c.path(0), nil, 200)
	assertSelection(t, v, "view")
	// 未核准的事项和旧版本对象都不允许套用快捷期限。
	for _, entry := range v["items"].([]any) {
		if entry.(object)["usable"] == true {
			t.Fatal("目录变更后旧上限仍可授予")
		}
	}
}
