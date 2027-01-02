// 以当前已开通企业的真实接口办理人员及管理授权。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// bindEditor 在隔离企业内开户并按核对结果对上员工，保留密文仅供独立重登。
func bindEditor(t *testing.T, f *fixture) (any, object) {
	t.Helper()
	catalog(t, f, "editor")
	in := editorInput(t, f)
	data := in["directory"].(object)["data"].(object)
	id := hireLinked(t, f, in)
	return id, object{"username": data["username"], "password": data["password"], "grant_type": "password"}
}

// editExisting 目录、身份、企业分别使用当前表单中取得的版本。
func editExisting(t *testing.T, f *fixture, id any) object {
	t.Helper()
	row := memberEntry(t, f, "users", id)
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	d := object{"id": id, "requestKey": rand.Text(), "data": object{}, "expectedVersion": row["version"]}
	return object{"directory": d, "guardVersion": v["guardVersion"], "accountVersion": v["account"].(object)["version"], "reason": "人员职责调整"}
}

// TestEditorAdminGrant 增设管理员时须从本人账号授权。预览、确认和原管理员均可回读。
func TestEditorAdminGrant(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "ADD", "until": managerState(t, f, 0)["gapAt"]}
	before := f.call(t, editorPath+"/preview", in, 200)["administrator"].(object)
	if before["personKey"] != "m1" || before["action"] != "ADD" || sizeOf(managerState(t, f, uint32(id.(float64)))["windows"]) != 0 {
		t.Fatal("候选人或预览写入有误")
	}
	f.call(t, editorPath+"/apply", in, 200)
	checkEditorHandover(t, f, id, login)
}

// checkEditorHandover 使用独立登录和与原资格等长的覆盖，再交接给已授权管理员。
func checkEditorHandover(t *testing.T, f *fixture, id any, login object) {
	t.Helper()
	second := *f
	second.token = ""
	second.token = second.call(t, "login", login, 200)["access_token"].(string)
	second.call(t, editorPath, nil, 200)
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "HANDOVER"}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	f.call(t, editorPath, nil, 403)
	second.call(t, editorPath, nil, 200)
}

// TestEditorRollback 解除关联时发生的事件写入故障不允许留下资料、身份和版本的部分更新。
func TestEditorRollback(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	in := editExisting(t, f, id)
	d := in["directory"].(object)
	d["data"], d["updateMask"] = object{"description": "关联备注"}, []string{"description"}
	in["identityAction"] = "UNBIND"
	f.call(t, editorPath+"/preview", in, 200)
	old := *f
	old.token = old.call(t, "login", login, 200)["access_token"].(string)
	c := allocationCase{fixture: f}
	c.failFirstEvent()
	f.call(t, editorPath+"/apply", in, 503)
	old.call(t, "me", nil, 200)
	f.verifyEditorHistory(t, id)
	if memberEntry(t, f, "users", id)["description"] == "关联备注" {
		t.Fatal("部分资料已提交")
	}
	f.call(t, editorPath+"/apply", in, 200)
	old.call(t, "me", nil, 401)
	verifyChangedEditor(t, f, id)
}

// verifyChangedEditor 换人改由两位管理员核对，解除后对上新的人，历史关联与新账号同时可见。
func verifyChangedEditor(t *testing.T, f *fixture, id any) {
	t.Helper()
	linkPerson(t, f, uint32(id.(float64)), "m2")
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if v["account"].(object)["personKey"] != "m2" || sizeOf(v["bindings"]) != 2 || memberEntry(t, f, "users", id)["description"] != "关联备注" {
		t.Fatal("换绑历史或备注未保存")
	}
}

// TestEditorMixedTarget 防止在嵌套申请中替换对象，确认申请不可被改写。
func TestEditorMixedTarget(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "ADD", "userId": 1, "until": managerState(t, f, 0)["gapAt"]}
	f.call(t, editorPath+"/preview", in, 400)
	delete(in, "administrator")
	in["identityAction"] = "UNBIND"
	f.call(t, editorPath+"/preview", in, 200)
	in["reason"] = "替换受理依据"
	f.call(t, editorPath+"/apply", in, 409)
	f.verifyEditorHistory(t, id)
}

// TestEditorCommonRole 绑定时一并选择 Holo 通用角色，不能在清退旧身份权限时误删新分工。
func TestEditorCommonRole(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "common")
	role := enterpriseMemberRole(t, f)
	in, _ := soleLinkInput(t, f)
	d := in["directory"].(object)
	d["data"], d["updateMask"] = object{"roleIds": []any{role}}, []string{"roleIds"}
	f.call(t, editorPath+"/preview", in, 200)
	id := f.call(t, editorPath+"/apply", in, 200)["id"]
	if !memberPair(t, f, object{"id": float64(role)}, object{"id": id}) {
		t.Fatal("新分工未同步")
	}
}

// TestEditorMultiScopes 新对上员工的账号同时办理两个角色，按角色分配不同对象，无一项重复。
func TestEditorMultiScopes(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "two")
	first := enterpriseMemberRole(t, f)
	second := secondEditorRole(t, f)
	in, _ := soleLinkInput(t, f)
	in["allocations"] = []object{editorAllocation(first, "a"), editorAllocation(second, "b")}
	p := f.call(t, editorPath+"/preview", in, 200)
	if sizeOf(p["allocations"]) != 2 {
		t.Fatal("未完整预览")
	}
	// 预览不能留下关联或分工，重复确认也不能再开一个账号。
	ctx := viewer.NewSystemViewerContext(t.Context())
	if f.db.Client.HcmPersonBinding.Query().ExistX(ctx) || f.db.Client.HcmAssignment.Query().CountX(ctx) != 1 {
		t.Fatal("预览提前写入")
	}
	id := f.call(t, editorPath+"/apply", in, 200)["id"]
	f.call(t, editorPath+"/apply", in, 200)
	onlyDirectoryRows(t, f, "users", 2)
	checkEditorScopes(t, f, id, first)
	checkSecondScope(t, f, id, second)
}

// secondEditorRole 两角色沿用已核准的门店事项。
func secondEditorRole(t *testing.T, f *fixture) uint32 {
	t.Helper()
	row := bookRoleAction(t, f, object{"action": "CREATE", "name": "门店协作员", "code": "roster-helper", "description": "二店协作"})
	id := uint32(row["id"].(float64))
	f.approveTemplate(t, templateRequest(f.roleView(t, id), "EDIT", []object{templateRule()}))
	bookRoleAction(t, f, object{"action": "ENABLE", "id": id, "expectedVersion": "2"})
	return id
}

// editorAllocation 客户端只选角色、事项、独立范围与期限。
func editorAllocation(role uint32, store string) object {
	return object{"action": "ASSIGN", "roleId": role, "sourceVersion": "v1", "choices": []object{choice("view", store)},
		"until": time.Now().UTC().Add(time.Hour).Format(time.RFC3339)}
}

// checkEditorScopes 角色页与用户页一致，单项撤回不影响另一角色。
func checkEditorScopes(t *testing.T, f *fixture, id any, role uint32) {
	t.Helper()
	c := allocationCase{fixture: f, roleID: role}
	uid := uint32(id.(float64))
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if sizeOf(v["assignments"]) != 2 || !memberPair(t, f, object{"id": float64(role)}, object{"id": id}) {
		t.Fatal("用户和角色成员不一致")
	}
	assertSelection(t, f.call(t, c.path(uid), nil, 200), "view", "a")
	in := editExisting(t, f, id)
	in["allocations"] = []object{{"action": "REVOKE", "roleId": role, "sourceVersion": "v1"}}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
}

// checkSecondScope 核对未被编辑的角色保留独立范围。
func checkSecondScope(t *testing.T, f *fixture, id any, role uint32) {
	t.Helper()
	c := allocationCase{fixture: f, roleID: role}
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if sizeOf(v["assignments"]) != 1 || !memberPair(t, f, object{"id": float64(role)}, object{"id": id}) {
		t.Fatal("未变角色被误删")
	}
	assertSelection(t, f.call(t, c.path(uint32(id.(float64))), nil, 200), "view", "b")
}
