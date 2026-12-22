// 两个页面通过同一条 UpdateUser 命令维护角色。只使用随机 PostgreSQL 测试模式。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// memberWorkspace 使用已有平台首管和目录申请建立一个普通角色成员。
func memberWorkspace(t *testing.T) (*fixture, object, object) {
	t.Helper()
	f := workspaceFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	role, usr, _ := directoryReader(t, f)
	return f, role, usr
}

// memberEntry 通过真实列表接口，以稳定编号匹配同一用户或角色。
func memberEntry(t *testing.T, f *fixture, path string, id any) object {
	t.Helper()
	items := f.call(t, path+"?all=true", nil, 200)["items"].([]any)
	for _, v := range items {
		if row := v.(object); row["id"] == id {
			return row
		}
	}
	t.Fatalf("%s 列表找不到编号 %v", path, id)
	return nil
}

// memberPair 比较角色成员列表与用户的角色集合。
func memberPair(t *testing.T, f *fixture, role, usr object) bool {
	t.Helper()
	a := memberEntry(t, f, "users", usr["id"])
	b := memberEntry(t, f, "roles", role["id"])
	roles, _ := a["roleIds"].([]any)
	users, _ := b["memberIds"].([]any)
	direct, inverse := slices.Contains(roles, b["id"]), slices.Contains(users, a["id"])
	if direct != inverse {
		t.Fatal("角色成员与用户角色不一致")
	}
	return direct
}

// memberVersions 读取企业版本和真实目录审计数量。
func memberVersions(t *testing.T, f *fixture) (int64, int) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	return db.HcmTenantGuard.Query().OnlyX(ctx).Version, db.DirectoryChange.Query().CountX(ctx)
}

// TestHoloMembersReceipt 用户入口分配，角色成员入口撤销，重复请求不重复记账。
func TestHoloMembersReceipt(t *testing.T) {
	f, role, usr := memberWorkspace(t)
	if !memberPair(t, f, role, usr) {
		t.Fatal("开户分配没有同步")
	}
	path := fmt.Sprintf("users/%v", usr["id"])
	f.putDirectory(t, path, dirUpdate(usr, "status", "DISABLED"), 403)
	before, count := memberVersions(t, f)
	cmd := dirUpdate(usr, "roleIds", []uint32{})
	a := f.putDirectory(t, path, cmd, 200)
	b := f.putDirectory(t, path, cmd, 200)
	// 原请求重放与过期请求、同键不同内容分别处理。
	f.putDirectory(t, path, dirUpdate(usr, "roleIds", []uint32{}), 409)
	cmd["data"] = object{"roleIds": []any{role["id"]}}
	f.putDirectory(t, path, cmd, 409)
	if memberPair(t, f, role, usr) || a["version"] != b["version"] {
		t.Fatal("撤销或重放不一致")
	}
	assertMemberVersion(t, f, before, count)
}

// assertMemberVersion 只有一次生效的变更应推进一份授权版本和审计。
func assertMemberVersion(t *testing.T, f *fixture, version int64, count int) {
	t.Helper()
	after, total := memberVersions(t, f)
	if after != version+1 || total != count+1 {
		t.Fatalf("授权版本 %d → %d，审计数 %d → %d", version, after, count, total)
	}
}

// assertMemberRace 在版本一致的两个表单之间制造真实并发。
func assertMemberRace(t *testing.T, f *fixture, path string, cmds []object) {
	t.Helper()
	gate := make(chan struct{})
	result := make(chan int, 2)
	for _, cmd := range cmds {
		body, err := json.Marshal(cmd)
		ensure(t, err)
		go func() {
			<-gate
			result <- memberStatus(f, path, body)
		}()
	}
	// 两份独立的表单同时提交。
	close(gate)
	codes := []int{<-result, <-result}
	slices.Sort(codes)
	if !slices.Equal(codes, []int{200, 409}) {
		t.Fatalf("并发提交状态 %v", codes)
	}
}

// memberStatus 只返回状态码，测试主协程统一核对结果。
func memberStatus(f *fixture, path string, body []byte) int {
	req := httptest.NewRequest("PUT", "/admin/v1/"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	return out.Code
}

// TestHoloMembersConcurrent 账号页和角色成员页不能分别建立同一条关系。
func TestHoloMembersConcurrent(t *testing.T) {
	f, _, usr := memberWorkspace(t)
	data := object{"name": "另一角色", "code": "another", "status": "ON"}
	role := f.call(t, "roles", object{"requestKey": rand.Text(), "data": data}, 200)
	path := fmt.Sprintf("users/%v", usr["id"])
	before, count := memberVersions(t, f)
	ids := []any{role["id"]}
	cmds := []object{dirUpdate(usr, "roleIds", ids), dirUpdate(usr, "roleIds", ids)}
	assertMemberRace(t, f, path, cmds)
	// 两次均提交到用户修改接口。仅一个版本能提交。
	if !memberPair(t, f, role, usr) {
		t.Fatal("成员分配未生效")
	}
	assertMemberVersion(t, f, before, count)
}
