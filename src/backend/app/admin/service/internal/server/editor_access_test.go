// Holo 用户资料及多种角色职责在一个企业级事务内核验。
package server_test

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"log"
	"maps"
	"regexp"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

const editorPath = "enterprise-users/editor"

// editorInput 新用户连同核准人员的申请。选账版里不能一人办成，其他用例交给 hireLinked 准备数据。
func editorInput(t *testing.T, f *fixture) object {
	t.Helper()
	base := f.call(t, editorPath, nil, 200)
	fields := newAccountInput(t, f)
	name := "unified_member"
	data := object{"username": name, "realname": "门店经办人", "password": fields["password"], "status": "NORMAL"}
	dir := object{"requestKey": rand.Text(), "data": data}
	return object{"directory": dir, "guardVersion": base["guardVersion"], "identityAction": "BIND", "personKey": "m1", "reason": "核准入职"}
}

// hireLinked 先在新建用户接口开户，再用核对通过时的同一个写入函数对上员工，申请里的角色和分工最后在用户页办理。
func hireLinked(t *testing.T, f *fixture, in object) any {
	t.Helper()
	d := in["directory"].(object)
	data := maps.Clone(d["data"].(object))
	roles := data["roleIds"]
	delete(data, "roleIds")
	id := openAccount(t, f, object{"data": data, "requestKey": d["requestKey"]})
	linkPerson(t, f, uint32(id.(float64)), in["personKey"].(string))
	if in["allocations"] != nil {
		assignLinked(t, f, id, object{"allocations": in["allocations"], "roles": roles})
		return id
	}
	// 只有通用角色时在用户目录办理。
	if roles != nil {
		f.putDirectory(t, fmt.Sprint("users/", id), dirUpdate(memberEntry(t, f, "users", id), "roleIds", roles), 200)
	}
	return id
}

// accountLine 新建用户接口自带的一行固定文案，不含任何资料。
var accountLine = regexp.MustCompile(`(?m)^[0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} 【通用管理-新增用户】请求=已收到\n`)

// openAccount 在新建用户接口开户。有的用例正在逐行核对人事日志，这里只扣下那一行固定文案，其余内容原样交给它检查。
func openAccount(t *testing.T, f *fixture, in object) any {
	t.Helper()
	before, out := log.Writer(), &bytes.Buffer{}
	log.SetOutput(out)
	defer func() {
		log.SetOutput(before)
		_, _ = before.Write(accountLine.ReplaceAll(out.Bytes(), nil))
	}()
	id := f.call(t, "users", in, 200)["id"]
	// 固定文案只能有一行，多出来的说明接口行为变了。
	if n := len(accountLine.FindAll(out.Bytes(), -1)); n != 1 {
		t.Fatalf("开户日志 %d 行，应为 1 行", n)
	}
	return id
}

// assignLinked 在用户编辑页一起办理业务分工和通用角色。
func assignLinked(t *testing.T, f *fixture, id any, work object) {
	t.Helper()
	in := editExisting(t, f, id)
	in["allocations"] = work["allocations"]
	if d := in["directory"].(object); work["roles"] != nil {
		d["data"], d["updateMask"] = object{"roleIds": work["roles"]}, []string{"roleIds"}
	}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
}

// soleLinkInput 只有一位管理员时，为授权目录已登记的账号首次对人，是用户编辑页唯一还能一步办理关联和分工的情形。返回编辑申请和登录凭据。
func soleLinkInput(t *testing.T, f *fixture) (object, object) {
	t.Helper()
	base := editorInput(t, f)
	data := base["directory"].(object)["data"].(object)
	id := f.call(t, "users", object{"data": data, "requestKey": rand.Text()}, 200)["id"]
	registerManager(t, uint32(id.(float64)), "m1")
	in := editExisting(t, f, id)
	in["identityAction"], in["personKey"], in["reason"] = "BIND", "m1", base["reason"]
	return in, object{"username": data["username"], "password": data["password"], "grant_type": "password"}
}

// TestEditorUnavailable 未授权或未选择完整账套均不能读写。
func TestEditorUnavailable(t *testing.T) {
	f := bookFixture(t)
	f.call(t, editorPath, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, editorPath, nil, 403)
}

// TestEditorCreateBound 已开的账号预览后没有半成品，确认只办一次，未预览不能确认。
func TestEditorCreateBound(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "editor")
	in, _ := soleLinkInput(t, f)
	f.call(t, editorPath+"/apply", in, 409)
	before := f.call(t, editorPath+"/preview", in, 200)
	if before["identity"].(object)["nextPerson"] != "m1" {
		t.Fatal("未返回实际核准人员")
	}
	// 预览不能提前建立关联。
	if f.db.Client.HcmPersonBinding.Query().ExistX(viewer.NewSystemViewerContext(t.Context())) {
		t.Fatal("预览提前建立了人员关联")
	}
	first := f.call(t, editorPath+"/apply", in, 200)
	if f.call(t, editorPath+"/apply", in, 200)["id"] != first["id"] {
		t.Fatal("重复办理")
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
	f := templateFixture(t)
	catalog(t, f, "approved")
	in, _ := soleLinkInput(t, f)
	f.call(t, editorPath+"/preview", in, 200)
	catalog(t, f, "updated")
	f.call(t, editorPath+"/apply", in, 409)
	onlyDirectoryRows(t, f, "users", 2)
	// 账号在预览前已经开好，这里核对没有留下关联，也没有改动账号版本。
	if row := detail(t, f, object{"id": in["directory"].(object)["id"]}); row["personKey"] != "" || row["version"] != "1" {
		t.Fatal("失效的核准人员仍被关联")
	}
}

// verifyEditorHistory 受理后从独立读取接口核对账号身份和历史。
func (f *fixture) verifyEditorHistory(t *testing.T, id any) {
	t.Helper()
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 200)
	if v["account"].(object)["personKey"] != "m1" || sizeOf(v["bindings"]) != 1 {
		t.Fatal("绑定或历史回读错误")
	}
}
