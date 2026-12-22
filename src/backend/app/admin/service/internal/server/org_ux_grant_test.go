// 成员添加复用原账号编辑事务，核对目录、业务范围与目标人会话三处回读。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// uxAssign 只发一次业务提交，同号重复应回读原回执。
func uxAssign(t *testing.T, f *fixture, id any, allocation object) {
	t.Helper()
	q := editExisting(t, f, id)
	q["allocations"] = []object{allocation}
	p := f.call(t, editorPath+"/preview", q, 200)
	if sizeOf(p["allocations"]) != 1 {
		t.Fatal("预览缺失")
	}
	r := f.call(t, editorPath+"/apply", q, 200)
	if r["id"] != id || f.call(t, editorPath+"/apply", q, 200)["id"] != id {
		t.Fatal("重复提交未回读原号")
	}
}

// uxHire 以企业统一编辑开户并绑定同名不同人的身份，可先登记一个或多个通用角色。
func uxHire(t *testing.T, f *fixture, key string, linked ...uint32) (any, object) {
	t.Helper()
	in := editorInput(t, f)
	in["personKey"] = key
	data := in["directory"].(object)["data"].(object)
	data["username"] = "tested_" + key
	if len(linked) > 0 {
		data["roleIds"] = linked
	}
	f.call(t, editorPath+"/preview", in, 200)
	id := f.call(t, editorPath+"/apply", in, 200)["id"]
	return id, object{"username": data["username"], "password": data["password"], "grant_type": "password"}
}

// TestOrgUXGrantExisting 已关联成员保持唯一目录关联和未选角色。
func TestOrgUXGrantExisting(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "ux-grant")
	role, other := enterpriseMemberRole(t, f), secondEditorRole(t, f)
	id, login := uxHire(t, f, "m1", role, other)
	ctx := viewer.NewSystemViewerContext(t.Context())
	before := f.db.Client.MembershipRole.Query().Where(membershiprole.RoleID(role)).OnlyX(ctx)
	uxAssign(t, f, id, editorAllocation(role, "a"))
	after := f.db.Client.MembershipRole.Query().Where(membershiprole.RoleID(role)).OnlyX(ctx)
	if before.ID != after.ID || !memberPair(t, f, object{"id": float64(other)}, object{"id": id}) {
		t.Fatal("重复关联或无关角色被改动")
	}
	me := storeMember{uint32(id.(float64)), directLogin(t, f, login)}
	me.expect(t, role, "view/a")
}

// TestOrgUXGrantSeparate 同一角色的两人各限一家门店，一人多店或撤销不能影响另一人。
func TestOrgUXGrantSeparate(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "ux-grant")
	role := enterpriseMemberRole(t, f)
	x, one := uxHire(t, f, "m1")
	y, two := uxHire(t, f, "m2")
	uxAssign(t, f, x, editorAllocation(role, "a"))
	uxAssign(t, f, y, editorAllocation(role, "b"))
	a := storeMember{uint32(x.(float64)), directLogin(t, f, one)}
	b := storeMember{uint32(y.(float64)), directLogin(t, f, two)}
	a.expect(t, role, "view/a")
	b.expect(t, role, "view/b")
	q := editorAllocation(role, "a")
	q["choices"] = []object{choice("view", "a", "b")}
	uxAssign(t, f, float64(a.id), q)
	a.expect(t, role, "view/a", "view/b")
	uxAssign(t, f, float64(a.id), object{"action": "REVOKE", "roleId": role, "sourceVersion": "v1"})
	a.session.call(t, allocationMine, nil, 403)
	b.expect(t, role, "view/b")
}

// TestOrgUXGrantFuture 预约只在预定日期生效，未生效前本人不得获得业务范围。
func TestOrgUXGrantFuture(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	role := enterpriseMemberRole(t, f)
	q := editorAllocation(role, "a")
	q["from"] = time.Now().UTC().Add(20 * time.Minute).Format(time.RFC3339)
	uxAssign(t, f, id, q)
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if sizeOf(v["assignments"]) != 1 {
		t.Fatal("预约丢失")
	}
	me := storeMember{uint32(id.(float64)), directLogin(t, f, login)}
	me.session.call(t, allocationMine, nil, 403)
}

// TestOrgUXGrantRollback 首次分配在审计失败时不产生单边结果，同请求重试后完整可读。
func TestOrgUXGrantRollback(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	role := enterpriseMemberRole(t, f)
	q := editExisting(t, f, id)
	q["allocations"] = []object{editorAllocation(role, "a")}
	f.call(t, editorPath+"/preview", q, 200)
	c := allocationCase{fixture: f, roleID: role}
	c.failFirstEvent()
	f.call(t, editorPath+"/apply", q, 503)
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if sizeOf(v["assignments"]) != 0 || memberPair(t, f, object{"id": float64(role)}, object{"id": id}) {
		t.Fatal("故障后残留授权")
	}
	f.call(t, editorPath+"/apply", q, 200)
	if !memberPair(t, f, object{"id": float64(role)}, object{"id": id}) {
		t.Fatal("重试后缺少目录关系")
	}
	me := storeMember{uint32(id.(float64)), directLogin(t, f, login)}
	me.expect(t, role, "view/a")
}

// TestOrgUXGrantHistory 已结清关系独立展示，不能重新参与角色编辑或借用前身份。
func TestOrgUXGrantHistory(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	role := enterpriseMemberRole(t, f)
	uxAssign(t, f, id, editorAllocation(role, "a"))
	uxAssign(t, f, id, object{"action": "REVOKE", "roleId": role, "sourceVersion": "v1"})
	path := fmt.Sprint(editorPath, "?userId=", id)
	checkPreviousGrant(t, f, path, role)
	in := editExisting(t, f, id)
	in["identityAction"], in["personKey"] = "REBIND", "m2"
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	if sizeOf(f.call(t, path, nil, 200)["previousAssignments"]) != 0 {
		t.Fatal("不得展示前任身份的授权")
	}
}

// checkPreviousGrant 单独核实已撤权的原角色和真实撤销时刻。
func checkPreviousGrant(t *testing.T, f *fixture, path string, role uint32) {
	t.Helper()
	v := f.call(t, path, nil, 200)
	if sizeOf(v["assignments"]) != 0 || sizeOf(v["previousAssignments"]) != 1 {
		t.Fatal("撤权未分离为历史记录")
	}
	old := v["previousAssignments"].([]any)[0].(object)
	if old["roleId"] != float64(role) || old["revokedAt"] == nil || old["revokedAt"] == "" {
		t.Fatal("缺少撤权时间")
	}
}

// TestOrgUXGrantBounds 无截止、超过可授期限或对象越界时不允许落库。
func TestOrgUXGrantBounds(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	role := enterpriseMemberRole(t, f)
	for _, end := range []string{"", time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339), "outside"} {
		in := editExisting(t, f, id)
		q := editorAllocation(role, "a")
		if end == "outside" {
			q["choices"] = []object{choice("view", "privileged")}
		} else {
			q["until"] = end
		}
		in["allocations"] = []object{q}
		f.call(t, editorPath+"/preview", in, 400)
	}
	if memberPair(t, f, object{"id": float64(role)}, object{"id": id}) {
		t.Fatal("未核准成员写入")
	}
}
