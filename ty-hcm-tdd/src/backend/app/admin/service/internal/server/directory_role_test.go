// 对照真实 Kratos 操作校验菜单、接口和登录失效行为。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/tx7do/go-utils/crypto"
)

// putDirectory 通过生成的 HTTP 路由提交带版本的字段掩码。
func (f *fixture) putDirectory(t *testing.T, path string, in object, want int) object {
	t.Helper()
	body, err := json.Marshal(in)
	ensure(t, err)
	req := httptest.NewRequest("PUT", "/admin/v1/"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var got object
	ensure(t, json.Unmarshal(out.Body.Bytes(), &got))
	if out.Code != want {
		t.Fatalf("更新 %s 期望 %d 实际 %d 原因 %v", path, want, out.Code, got["reason"])
	}
	return got
}

// dirUpdate 准备单字段编辑，保留未提交关系。
func dirUpdate(receipt object, key string, value any) object {
	return object{"requestKey": rand.Text(), "data": object{key: value}, "expectedVersion": receipt["version"], "updateMask": []string{key}}
}

// directoryReader 在新企业上建立通用角色并给用户授权。
func directoryReader(t *testing.T, f *fixture) (object, object, object) {
	t.Helper()
	items := f.call(t, "permissions?all=true", nil, 200)["items"].([]any)
	if len(items) != 8 {
		t.Fatal("权限树缺项")
	}
	read := items[0].(object)
	if read["code"] != "directory:org:read" {
		t.Fatal("目录首项不是组织菜单")
	}
	role := object{"name": "组织查看员", "code": "reading", "status": "ON", "permissionIds": []any{read["id"]}}
	rec := f.call(t, "roles", object{"data": role, "requestKey": rand.Text()}, 200)
	// 随机口令只在当前测试进程使用。
	encrypted, err := crypto.AesEncrypt([]byte(rand.Text()), []byte(f.key), []byte(f.key))
	ensure(t, err)
	login := object{"username": "org_reader", "password": base64.StdEncoding.EncodeToString(encrypted), "grant_type": "password"}
	user := object{"username": login["username"], "password": login["password"], "realname": "查看员", "roleIds": []any{rec["id"]}, "status": "NORMAL"}
	return rec, f.call(t, "users", object{"data": user, "requestKey": rand.Text()}, 200), login
}

// TestDirectoryRevocation 最新分配决定同一会话是否可办，不能用旧地址绕过。
func TestDirectoryRevocation(t *testing.T) {
	f := directoryFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	role, account, login := directoryReader(t, f)
	// 先用另一会话验证获准的唯一菜单。
	reader := *f
	reader.token = reader.call(t, "login", login, 200)["access_token"].(string)
	reader.call(t, "org-units", nil, 200)
	reader.call(t, "users", nil, 403)
	reader.call(t, "roles", nil, 403)
	reader.call(t, "org-units", object{"requestKey": rand.Text(), "data": object{"name": "无权新增"}}, 403)
	// 局部更新不影响原授权；随后撤销必须立即失效。
	path := fmt.Sprintf("users/%v", account["id"])
	saved := f.putDirectory(t, path, dirUpdate(account, "realname", "成员新名"), 200)
	reader.call(t, "org-units", nil, 200)
	verifyRoleRevoke(t, f, &reader, role)
	f.putDirectory(t, path, dirUpdate(saved, "status", "DISABLED"), 200)
	reader.call(t, "me", nil, 401)
}

// verifyRoleRevoke 验证撤销影响当前会话，不能遗留菜单和按钮。
func verifyRoleRevoke(t *testing.T, admin, reader *fixture, role object) {
	t.Helper()
	path := fmt.Sprintf("roles/%v", role["id"])
	admin.putDirectory(t, path, dirUpdate(role, "permissionIds", []int{}), 200)
	reader.call(t, "org-units", nil, 403)
	if reader.call(t, "me", nil, 200)["homePath"] != "/app/welcome" {
		t.Fatal("无权限仍有业务入口")
	}
	if codes, ok := reader.call(t, "perm-codes", nil, 200)["codes"].([]any); ok && len(codes) > 0 {
		t.Fatal("仍有旧权限码")
	}
}
