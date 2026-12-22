package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/reconcile"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
)

// TestWorkspaceCutoverRoutes 用在用的账套模式逐一发出旧操作，再用原版重登同一隔离库。
func TestWorkspaceCutoverRoutes(t *testing.T) {
	f := profileFixture(t)
	role := enterpriseMemberRole(t, f)
	f.call(t, "logout", object{}, 200)
	f.token = ""
	catalog(t, f, "book-test")
	checkRetired(t, f, 401)
	tokens := f.call(t, "login", f.login, 200)
	f.token = tokens["access_token"].(string)
	renewed := f.call(t, "refresh-token", object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}, 200)
	f.token = renewed["access_token"].(string)
	cutoverReads(t, f, role)
	cutoverWrites(t, f)
	f.call(t, "logout", object{}, 200)
	f.call(t, "me", nil, 401)
	cutoverOriginal(t, f)
}

// cutoverOriginal 候选服务退出后按旧版装配重登，原菜单和只读查询仍然可用。
func cutoverOriginal(t *testing.T, f *fixture) {
	t.Helper()
	f.restart()
	f.call(t, "me", nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	if f.call(t, "me", nil, 200)["homePath"] != "/hcm/roles" {
		t.Fatal("原版重启未恢复旧首页")
	}
	f.call(t, "hcm/roles?page=1&pageSize=10", nil, 200)
	f.call(t, "logout", object{}, 200)
}

// cutoverReads 六个管理查询和本人范围仍需通过当前管理员或本人的权限核验。
func cutoverReads(t *testing.T, f *fixture, role uint32) {
	t.Helper()
	me := fmt.Sprint(f.call(t, "me", nil, 200)["homePath"])
	menu := fmt.Sprint(f.call(t, "routes", nil, 200))
	if !strings.HasPrefix(me, "/app/") || strings.Contains(menu, "/hcm/") || !strings.Contains(menu, "/app/permission/role") || !strings.Contains(menu, "/app/opm/user/list") {
		t.Fatal("菜单存在旧入口或未指向两个承接页面")
	}
	f.call(t, "perm-codes", nil, 200)
	f.call(t, "hcm/roles?page=1&pageSize=10", nil, 200)
	f.call(t, "hcm/accounts?page=1&pageSize=10", nil, 200)
	f.call(t, "hcm/accounts/1", nil, 200)
	f.call(t, peoplePath, nil, 200)
	f.call(t, fmt.Sprintf("%s?roleId=%d", allocationPath, role), nil, 200)
	f.call(t, mgmt+"?userId=1", nil, 200)
	f.call(t, "hcm/my-scopes", nil, 200)
}

// cutoverWrites 已迁移的六种请求不能写入，保留的两种管理员动作不可绕过有效申请与票据。
func cutoverWrites(t *testing.T, f *fixture) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	before, err := reconcile.Capture(ctx, f.db.Client)
	ensure(t, err)
	checkRetired(t, f, 410)
	old := object{"action": "LIMIT", "roleId": 2, "requestKey": "old-limit"}
	f.call(t, allocationPreview, old, 410)
	f.call(t, allocationChange, old, 410)
	f.call(t, planAdmin, object{}, 400)
	f.call(t, saveAdmin, object{}, 400)
	after, err := reconcile.Capture(ctx, f.db.Client)
	ensure(t, err)
	if !reconcile.Compare(before, after).CanRestore() {
		t.Fatal("原入口越过有效票据写入")
	}
}
