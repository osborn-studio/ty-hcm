// Holo 用户资料及多种角色职责在一个企业级事务内核验。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
)

const editorPath = "enterprise-users/editor"

// editorInput 新用户可以同一申请绑定独立核准人员。
func editorInput(t *testing.T, f *fixture) object {
	t.Helper()
	base := f.call(t, editorPath, nil, 200)
	fields := newAccountInput(t, f)
	name := "unified_member"
	data := object{"username": name, "realname": "门店经办人", "password": fields["password"], "status": "NORMAL"}
	dir := object{"requestKey": rand.Text(), "data": data}
	return object{"directory": dir, "guardVersion": base["guardVersion"], "identityAction": "BIND", "personKey": "m1", "reason": "核准入职"}
}

// TestEditorUnavailable 未授权或未选择完整账套均不能读写。
func TestEditorUnavailable(t *testing.T) {
	f := bookFixture(t)
	f.call(t, editorPath, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, editorPath, nil, 403)
}

// TestEditorCreateBound 预览后没有半成品，确认只建一次，错误身份不产生用户。
func TestEditorCreateBound(t *testing.T) {
	f := enterpriseFixture(t)
	catalog(t, f, "editor")
	in := editorInput(t, f)
	f.call(t, editorPath+"/apply", in, 409)
	before := f.call(t, editorPath+"/preview", in, 200)
	if before["identity"].(object)["nextPerson"] != "m1" {
		t.Fatal("未返回实际核准人员")
	}
	onlyDirectoryRows(t, f, "users", 1)
	first := f.call(t, editorPath+"/apply", in, 200)
	if f.call(t, editorPath+"/apply", in, 200)["id"] != first["id"] {
		t.Fatal("重复开户")
	}
	onlyDirectoryRows(t, f, "users", 2)
	user := memberEntry(t, f, "users", first["id"])
	if user["username"] != "unified_member" {
		t.Fatal("开户与身份未关联")
	}
	f.verifyEditorHistory(t, first["id"])
}

// TestEditorBadPerson 核准人员失效后不可沿用预览，整笔回滚。
func TestEditorBadPerson(t *testing.T) {
	f := enterpriseFixture(t)
	catalog(t, f, "approved")
	in := editorInput(t, f)
	f.call(t, editorPath+"/preview", in, 200)
	catalog(t, f, "updated")
	f.call(t, editorPath+"/apply", in, 409)
	onlyDirectoryRows(t, f, "users", 1)
}

// verifyEditorHistory 受理后从独立读取接口核对账号身份和历史。
func (f *fixture) verifyEditorHistory(t *testing.T, id any) {
	t.Helper()
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if v["account"].(object)["personKey"] != "m1" || sizeOf(v["bindings"]) != 1 {
		t.Fatal("绑定或历史回读错误")
	}
}
