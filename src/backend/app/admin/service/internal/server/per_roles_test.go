// 通过企业角色模板、人员分配及实际登录验证菜单与业务授权交集。
package server_test

import "testing"

// perRole 使用同一条已核准规则配置预设与自定义角色。
func perRole(t *testing.T, f *fixture, code string) uint32 {
	t.Helper()
	var role object
	if code == "custom" {
		role = bookRoleAction(t, f, object{"action": "CREATE", "name": "入职经办员", "code": "per-entry", "description": "门店办理入职"})
	} else {
		role = f.call(t, definitions+"?query="+code, nil, 200)["items"].([]any)[0].(object)
		approvedRoleFile(t, role, "approved1", []object{})
	}
	// 不同角色在相同规则下必须看到完全相同的门店。
	id := uint32(role["id"].(float64))
	rule := templateRule()
	rule["itemId"] = "per.entry"
	f.approveTemplate(t, templateRequest(f.roleView(t, id), "EDIT", []object{rule}))
	if code == "custom" {
		bookRoleAction(t, f, object{"action": "ENABLE", "id": id, "expectedVersion": "2"})
	}
	return id
}

// perRoleUser 角色上限包含两店，当前成员仅经办第一家。
func perRoleUser(t *testing.T, f *fixture, role uint32) (any, *fixture) {
	t.Helper()
	catalog(t, f, "per")
	input := editorInput(t, f)
	allocation := editorAllocation(role, "a")
	allocation["choices"] = []object{choice("per.entry", "a")}
	input["allocations"] = []object{allocation}
	data := input["directory"].(object)["data"].(object)
	f.call(t, editorPath+"/preview", input, 200)
	id := f.call(t, editorPath+"/apply", input, 200)["id"]
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return id, directLogin(t, f, login)
}

// perAdminUser 受保护管理员须按独立管理资格开通，业务能力另行授予。
func perAdminUser(t *testing.T, f *fixture, role uint32) (any, *fixture) {
	t.Helper()
	catalog(t, f, "per")
	bad := editorInput(t, f)
	allocation := editorAllocation(role, "a")
	allocation["choices"] = []object{choice("per.entry", "a")}
	bad["allocations"] = []object{allocation}
	f.call(t, editorPath+"/preview", bad, 404)
	// 按管理人变更规则开通后，仍须独立取得人事权限。
	id, login := bindEditor(t, f)
	in := editExisting(t, f, id)
	in["administrator"] = object{"action": "ADD", "until": managerState(t, f, 0)["gapAt"]}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	a := directLogin(t, f, login)
	a.call(t, perCapabilitiesPath, nil, 403)
	perDirect(t, f, id, "entry")
	return id, a
}

// TestPERAccessRoles 五类实际成员先查回授权，再命中个人拒绝。
func TestPERAccessRoles(t *testing.T) {
	for _, code := range []string{"hcm:hr", "hcm:employee", "hcm:management", "platform:admin", "custom"} {
		t.Run(code, func(t *testing.T) {
			f := perFixture(t)
			create := perRoleUser
			if code == "platform:admin" {
				create = perAdminUser
			}
			id, a := create(t, f, perRole(t, f, code))
			checkPERProjection(t, a.call(t, perCapabilitiesPath, nil, 200), "entry")
			// 保留非人事授权，确保拒绝结论来自人事条件而非无权选账。
			directCommit(t, f, directRequest(t, f, id, "GRANT"))
			deny := directRequest(t, f, id, "DENY")
			deny["itemId"] = "per.entry"
			directCommit(t, f, deny)
			a.call(t, perCapabilitiesPath, nil, 403)
		})
	}
}
