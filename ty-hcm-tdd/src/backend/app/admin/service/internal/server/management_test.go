// 通过 Kratos 路由核对撤销范围前后的权限和原预览。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestAdminScopeLossHTTP 旧令牌仍可访问本人工作台，管理能力立即失效。
func TestAdminScopeLossHTTP(t *testing.T) {
	f := start(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	body := object{"name": "撤权前预览", "description": "查看本人排班", "action": "CREATE", "requestKey": rand.Text()}
	body["guardVersion"] = f.call(t, "hcm/roles/preview", body, 200)["guardVersion"]
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 独立数据库中只撤销范围，保留成员、管理员角色和登录会话。
	f.db.Client.HcmMemberScope.Update().SetRevokedAt(time.Now().UTC()).ExecX(ctx)
	if f.call(t, "me", nil, 200)["homePath"] != "/hcm/home" || len(f.call(t, "perm-codes", nil, 200)["codes"].([]any)) != 0 {
		t.Fatal("已撤权的管理员仍获得管理入口")
	}
	f.call(t, "hcm/roles", nil, 403)
	f.call(t, "hcm/roles/preview", body, 403)
	f.call(t, "hcm/roles/change", body, 403)
	// 被拒请求不能受理或写入业务结果。
	if f.db.Client.HcmCommand.Query().ExistX(ctx) || f.db.Client.Role.Query().CountX(ctx) != 4 {
		t.Fatal("撤权后请求仍被受理")
	}
}

// TestAdminProfileHTTP 普通成员不能从受限提示推断管理账套名称。
func TestAdminProfileHTTP(t *testing.T) {
	f := start(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 真实账套名称只在完整授权下可见。
	checkProfile(t, f, "ACTIVE", "独立测试账套")
	f.db.Client.HcmBook.Update().SetStatus("DISABLED").ExecX(ctx)
	checkProfile(t, f, "UNASSIGNED", "")
	f.db.Client.MembershipRole.Update().SetStatus("DISABLED").ExecX(ctx)
	checkProfile(t, f, "", "")
}

// checkProfile 权限提示只解释当前账号状态，不授予业务能力。
func checkProfile(t *testing.T, f *fixture, state, name string) {
	t.Helper()
	me := f.call(t, "me", nil, 200)
	if me["managementState"] != state || me["managementBookName"] != name {
		t.Fatal("受保护预设与账套状态未正确反映在本人信息")
	}
}

// TestAdminMultipleBooksHTTP 有两个完整范围时不代替用户选择账套。
func TestAdminMultipleBooksHTTP(t *testing.T) {
	f := start(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	ctx := viewer.NewSystemViewerContext(t.Context())
	c := f.db.Client
	scopetest.Grant(t, c, scopetest.Principal{Tenant: c.Tenant.Query().OnlyIDX(ctx), User: c.User.Query().OnlyIDX(ctx), Member: c.Membership.Query().OnlyIDX(ctx)})
	checkProfile(t, f, "SELECTION_REQUIRED", "")
	f.call(t, "hcm/roles", nil, 403)
}
