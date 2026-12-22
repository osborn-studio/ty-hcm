// 验证整合模式既有管理接口的受理边界，纯目录和原版独立回归。
package server_test

import (
	"fmt"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// workspaceFixture 与原版共享测试库及管理员引导，仅切换服务装配。
func workspaceFixture(t *testing.T) *fixture {
	t.Helper()
	return workspaceFrom(t, start(t))
}

// workspaceFrom 对已有样本切换装配，保持原始数据库、身份和请求凭据。
func workspaceFrom(t *testing.T, f *fixture) *fixture {
	t.Helper()
	db := f.db.Client
	ensure(t, directory.SeedPermissions(viewer.NewSystemViewerContext(t.Context()), db))
	auth := identity.New(db, f.key)
	rs := roles.New(db)
	m := service.Management{Directory: directory.NewWithMode(db, auth, directory.WorkspaceMode), Allocations: allocation.New(db, rs), Authority: adminchange.New(rs)}
	f.http = server.NewHTTP(service.NewPlatform(auth, rs, accounts.New(rs, auth), m))
	return f
}

// TestWorkspaceLogin 新首页及菜单由当前授权生成，续期后仍需鉴权。
func TestWorkspaceLogin(t *testing.T) {
	f := workspaceFixture(t)
	f.call(t, "hcm/accounts", nil, 401)
	tokens := f.call(t, "login", f.login, 200)
	f.token = tokens["access_token"].(string)
	me := f.call(t, "me", nil, 200)
	if me["homePath"] != "/app/opm/org_unit" {
		t.Fatal("整合版首页错误")
	}
	codes := f.call(t, "perm-codes", nil, 200)["codes"].([]any)
	if !slices.Contains(codes, any("hcm:directory:workspace")) || !slices.Contains(codes, any("hcm:account:manage")) {
		t.Fatal("管理标识缺失")
	}
	assertWorkspaceRoutes(t, f)
	renew := object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}
	f.token = f.call(t, "refresh-token", renew, 200)["access_token"].(string)
	f.call(t, "hcm/my-scopes", nil, 200)
	f.call(t, "logout", object{}, 200)
	f.call(t, "me", nil, 401)
}

// assertWorkspaceRoutes 任何菜单只允许指向新入口。
func assertWorkspaceRoutes(t *testing.T, f *fixture) {
	t.Helper()
	root := f.call(t, "routes", nil, 200)["items"].([]any)[0].(object)
	paths := []string{}
	for _, item := range root["children"].([]any) {
		paths = append(paths, item.(object)["path"].(string))
	}
	if !slices.Equal(paths, []string{"/app/opm/org_unit", "/app/opm/position", "/app/opm/user/list", "/app/permission/role", "/app/workbench"}) {
		t.Fatalf("意外导航 %v", paths)
	}
}

// TestWorkspaceLegacy 已退役操作明确拒绝，不把旧提交改写成新命令。
func TestWorkspaceLegacy(t *testing.T) {
	f := workspaceFixture(t)
	checkRetired(t, f, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	checkRetired(t, f, 410)
	_, account, login := directoryReader(t, f)
	f.call(t, "hcm/roles?page=1&pageSize=10", nil, 200)
	f.call(t, "hcm/accounts?page=1&pageSize=10", nil, 200)
	f.call(t, fmt.Sprintf("hcm/accounts/%v", account["id"]), nil, 200)
	f.token = f.call(t, "login", login, 200)["access_token"].(string)
	checkRetired(t, f, 403)
	checkWorkspaceDenials(t, f)
}

// checkRetired 旧用户创建和角色写入不得独立生效。
func checkRetired(t *testing.T, f *fixture, want int) {
	t.Helper()
	for _, path := range []string{"roles/preview", "roles/change", "accounts/preview", "accounts/change"} {
		result := f.call(t, "hcm/"+path, object{"action": "CREATE"}, want)
		if want == 410 && result["reason"] != "OPERATION_MOVED" {
			t.Fatal("未告知已迁移入口")
		}
	}
}

// checkWorkspaceDenials 普通用户不可由原地址取得管理员业务数据。
func checkWorkspaceDenials(t *testing.T, f *fixture) {
	t.Helper()
	for _, path := range []string{"roles", "accounts", "accounts/1", "account-people", "allocations", "administrators"} {
		f.call(t, "hcm/"+path, nil, 403)
	}
	for _, path := range []string{"accounts/preview", "accounts/change", "allocations/preview", "allocations/change", "administrators/preview", "administrators/change"} {
		f.call(t, "hcm/"+path, object{}, 403)
	}
	f.call(t, "hcm/my-scopes", nil, 200)
}
