// 企业用户编辑的账套判定与原始分配、编辑窗口、本人有效范围各自核对。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"net/http/httptest"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestORG01EditorNew 空白表单只读已选账套，不能预建账号。
func TestORG01EditorNew(t *testing.T) {
	f := templateFixture(t)
	db := f.db.Client
	ctx := viewer.NewSystemViewerContext(t.Context())
	db.HcmBook.Update().SetTimeZone("Asia/Kathmandu").ExecX(ctx)
	before := db.User.Query().CountX(ctx)
	start := time.Now()
	v := f.call(t, editorPath, nil, 200)
	checkPersonalContext(t, v, object{"bookId": "1", "timeZone": "Asia/Kathmandu"}, start)
	// 原空白表单保留原有字段的空值。
	if v["account"] != nil || v["evaluatedAt"] != nil && v["evaluatedAt"] != "" || before != db.User.Query().CountX(ctx) {
		t.Fatal("新建表单预建账号或改动原判定字段")
	}
}

// editorRead 以同一组账号和授权事实核对表单时钟及读前读后计数。
func editorRead(t *testing.T, f *fixture, id any) object {
	c := allocationCase{fixture: f}
	before := c.counts(t)
	start := time.Now()
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	checkPersonalContext(t, v, object{"bookId": "1", "timeZone": "Asia/Shanghai"}, start)
	// 原判定字段和新摘要必须同一毫秒以下精度。
	if v["evaluatedAt"] != v["context"].(object)["evaluatedAt"] || c.counts(t) != before {
		t.Fatal("判定时钟不一致或读操作意外写入")
	}
	return v
}

// historySubject 仅在本测试隔离库创建合成分配。
type historySubject struct {
	member  int64 // 当前成员。
	binding int64 // 当前人员关联。
	role    int64 // 普通员工预设。
}

// editorSubject 只使用本账号真实成员与绑定，不推算主键。
func editorSubject(t *testing.T, f *fixture, id uint32) historySubject {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	mid := db.Membership.Query().Where(membership.UserID(id)).OnlyX(ctx).ID
	bid := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(id)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx).ID
	rid := db.Role.Query().Where(role.Code("hcm:employee")).OnlyX(ctx).ID
	return historySubject{member: int64(mid), binding: bid, role: int64(rid)}
}

// period 不带私密材料的合成审批分配。
func (s historySubject) period(f *fixture, start time.Time) *ent.HcmAssignmentCreate {
	return f.db.Client.HcmAssignment.Create().SetTenantID(1).SetBookID(1).SetMembershipID(s.member).
		SetRoleID(s.role).SetBindingID(s.binding).SetAssignedBy(1).SetReason("核对归属").SetValidFrom(start).SetValidUntil(start.Add(time.Minute))
}

// TestORG01EditorHistory 最近五十条以更新时间优先，同更新时间按编号倒序。
func TestORG01EditorHistory(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	s := editorSubject(t, f, uint32(id.(float64)))
	ctx := viewer.NewSystemViewerContext(t.Context())
	base := time.Now().UTC().Truncate(time.Second).Add(-72 * time.Hour)
	// 第一条更新时间最新，其余时间相同。
	rows := make([]*ent.HcmAssignmentCreate, 52)
	for n := range rows {
		rows[n] = s.period(f, base.Add(time.Duration(n)*time.Hour)).SetUpdatedAt(base.Add(60 * time.Hour))
	}
	rows[0].SetUpdatedAt(base.Add(61 * time.Hour))
	f.db.Client.HcmAssignment.CreateBulk(rows...).ExecX(ctx)
	checkEditorOrder(t, editorRead(t, f, id), base)
	checkEditorRebind(t, f, id, s)
}

// checkEditorOrder 逐行核对独立期望，避免只检查数量。
func checkEditorOrder(t *testing.T, v object, base time.Time) {
	rows := v["previousAssignments"].([]any)
	if len(rows) != 50 || sizeOf(v["assignments"]) != 0 {
		t.Fatal("历史分配上限或当前分配错误")
	}
	// 第一条更新时间最新，其余从第 52 条倒序。
	for n, raw := range rows {
		index := 52 - n
		// 更新时间优先于分配编号。
		if n == 0 {
			index = 0
		}
		if raw.(object)["from"] != base.Add(time.Duration(index)*time.Hour).Format(time.RFC3339) {
			t.Fatalf("历史第 %d 条顺序不符", n+1)
		}
	}
}

// checkEditorRebind 历史随绑定改变，当前预约按成员列出，但不能带入新身份的可编辑选择。
func checkEditorRebind(t *testing.T, f *fixture, id any, old historySubject) {
	in := editExisting(t, f, id)
	in["identityAction"], in["personKey"] = "REBIND", "m2"
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	// 造仅属于旧绑定的未来预约，验证三个查询口径。
	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	old.period(f, start).ExecX(viewer.NewSystemViewerContext(t.Context()))
	v := editorRead(t, f, id)
	// 新身份的历史为空，预约仍属于成员原记录。
	if sizeOf(v["previousAssignments"]) != 0 || sizeOf(v["assignments"]) != 1 || v["account"].(object)["personKey"] != "m2" {
		t.Fatal("旧身份的已结束记录泄露或遗漏成员预约")
	}
	c := allocationCase{fixture: f, roleID: uint32(old.role)}
	rejectedAllocation(t, f, c.path(uint32(id.(float64))), 409)
}

// TestORG01EditorCutoff 核对上海次日十八时原定截止与十六时预约撤回。
func TestORG01EditorCutoff(t *testing.T) {
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	rid := enterpriseMemberRole(t, f)
	// 明日按上海日历确定，原单独立保留原定截止。
	sh, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	now := time.Now().In(sh)
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 18, 0, 0, 0, sh).UTC()
	rule := templateRule()
	rule["until"] = end.Add(time.Hour).Format(time.RFC3339)
	f.approveTemplate(t, templateRequest(f.roleView(t, rid), "EDIT", []object{rule}))
	// 分别核对原单、编辑段、本人和实际访问。
	c := allocationCase{fixture: f, roleID: rid}
	setEditorCutoff(t, &c, id, end)
	checkEditorCutoff(t, &c, id, end)
	user := directLogin(t, f, login)
	verifyEditorMine(t, user, end)
}

// setEditorCutoff 先经正式预览和受理建立当前分配，再模拟已登记的提前撤销。
func setEditorCutoff(t *testing.T, c *allocationCase, id any, end time.Time) {
	in := editExisting(t, c.fixture, id)
	assign := editorAllocation(c.roleID, "a")
	assign["until"] = end.Format(time.RFC3339)
	in["allocations"] = []object{assign}
	c.call(t, editorPath+"/preview", in, 200)
	c.call(t, editorPath+"/apply", in, 200)
	// 仅调整测试样本中这一角色的原分配撤销时间。
	ctx := viewer.NewSystemViewerContext(t.Context())
	a := c.db.Client.HcmAssignment.Query().Where(hcmassignment.RoleID(int64(c.roleID))).OnlyX(ctx)
	c.db.Client.HcmAssignment.UpdateOne(a).SetRevokedAt(end.Add(-2 * time.Hour)).ExecX(ctx)
}

// checkEditorCutoff 详情保留原始两时间，可编辑段以提前终止为准。
func checkEditorCutoff(t *testing.T, c *allocationCase, id any, end time.Time) {
	row := editorRead(t, c.fixture, id)["assignments"].([]any)[0].(object)
	revoked := end.Add(-2 * time.Hour).Format(time.RFC3339)
	if row["until"] != end.Format(time.RFC3339) || row["revokedAt"] != revoked {
		t.Fatal("详情未独立保留原申请与预约撤销")
	}
	// 只在可编辑段收紧。
	v := c.call(t, c.path(uint32(id.(float64))), nil, 200)
	if v["until"] != revoked {
		t.Fatal("可编辑段未按撤回时间收紧")
	}
}

// verifyEditorMine 不从管理表单推定实际访问。
func verifyEditorMine(t *testing.T, user *fixture, end time.Time) {
	mine := user.call(t, allocationMine, nil, 200)
	if sizeOf(mine["items"]) != 1 || mine["items"].([]any)[0].(object)["until"] != end.Add(-2*time.Hour).Format(time.RFC3339) {
		t.Fatal("本人实时期限与撤销不一致")
	}
	user.call(t, accessRoot+"use", object{"caseId": "view1"}, 200)
	user.call(t, accessRoot+"use", object{"caseId": "view2"}, 403)
}

// TestORG01EditorUnbound 仅有企业角色的账号不能从无绑定状态继承范围。
func TestORG01EditorUnbound(t *testing.T) {
	f := templateFixture(t)
	roleID := enterpriseMemberRole(t, f)
	id := addEnterpriseMember(t, f, roleID, 200)["id"]
	v := editorRead(t, f, id)
	if sizeOf(v["bindings"]) != 0 || sizeOf(v["previousAssignments"]) != 0 || sizeOf(v["assignments"]) != 0 {
		t.Fatal("未绑定账号意外继承事实")
	}
	// 无法识别的账号和原装配不得获得人员信息。
	editorRejected(t, f, editorPath+"?userId=4294967294", 404)
	f.restart()
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	// 原装配没有此路由，直接断言标准未注册响应。
	req := httptest.NewRequest("GET", "/admin/v1/"+editorPath, nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	if out.Code != 404 || out.Body.String() != "404 page not found\n" {
		t.Fatal("原装配路由未保持隐藏")
	}
}

// editorRejected 错误不得带出任何已加载的候选、绑定或时间。
func editorRejected(t *testing.T, f *fixture, path string, code int) {
	t.Helper()
	v := f.call(t, path, nil, code)
	// 已知敏感字段全部应当缺省。
	for _, name := range []string{"context", "account", "bindings", "assignments", "previousAssignments", "administrator"} {
		if v[name] != nil {
			t.Fatalf("拒绝响应泄露 %s", name)
		}
	}
}

// TestORG01EditorBook 跨账先核验初始账资格，换账后不得查用旧身份。
func TestORG01EditorBook(t *testing.T) {
	f := bookFixture(t)
	approvals := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	id := unassignedAccount(t, f)
	b := f.call(t, "books", bookPayload(approvals[0], "EDITOR"), 200)
	editorRead(t, f, id)
	path := fmt.Sprint(editorPath, "?userId=", id)
	old := *f
	// 原令牌失效，分账管理也不等于企业管理。
	f.token = f.call(t, "books/select", object{"bookId": b["id"]}, 200)["access_token"].(string)
	editorRejected(t, &old, path, 401)
	editorRejected(t, f, path, 403)
}

// TestORG01EditorDirect 直授权限仅由个人原单描述，不进入角色分配或编辑历史。
func TestORG01EditorDirect(t *testing.T) {
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	receipt := directCommit(t, f, q)
	panel := f.call(t, fmt.Sprint(accessRoot, "panel?userId=", id), nil, 200)
	row := panel["direct"].([]any)[0].(object)
	// 原单、编辑表单和本人结果分别验证。
	if row["id"] != receipt["id"] || row["until"] != q["until"] || row["dateFrom"] != q["dateFrom"] || row["dateTo"] != q["dateTo"] {
		t.Fatal("直授原单不一致")
	}
	v := editorRead(t, f, id)
	if sizeOf(v["assignments"]) != 0 || sizeOf(v["previousAssignments"]) != 0 {
		t.Fatal("直授误作角色分配")
	}
	user := directLogin(t, f, login)
	checkDirectDates(t, user.call(t, allocationMine, nil, 200), q)
	editorRejected(t, user, editorPath, 403)
}
