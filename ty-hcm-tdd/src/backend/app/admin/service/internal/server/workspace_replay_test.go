// 迁移前后通过真实登录和原受理编号回查两个写入口。
package server_test

import (
	"crypto/rand"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestWorkspaceReplay 已确认操作可回查，未受理请求不得借旧路径创建或改变原记录。
func TestWorkspaceReplay(t *testing.T) {
	f := accountFixture(t)
	payload := confirmInput(t, f, newAccountInput(t, f))
	created := f.call(t, changePath, payload, 200)
	role := object{"action": "CREATE", "name": "回查角色", "description": "整合验收", "requestKey": rand.Text()}
	role["guardVersion"] = f.call(t, "hcm/roles/preview", role, 200)["guardVersion"]
	accepted := f.call(t, "hcm/roles/change", role, 200)
	before := f.db.Client.HcmCommand.Query().CountX(viewer.NewSystemViewerContext(t.Context()))
	workspaceFrom(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	if f.call(t, changePath, payload, 200)["id"] != created["id"] || f.call(t, "hcm/roles/change", role, 200)["id"] != accepted["id"] {
		t.Fatal("旧受理编号改变")
	}
	checkWorkspaceDuplicate(t, f, payload, role)
	if f.db.Client.HcmCommand.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != before {
		t.Fatal("回查产生了新指令")
	}
}

// checkWorkspaceDuplicate 同键换意图必须冲突，未受理的确认只能提示已迁移。
func checkWorkspaceDuplicate(t *testing.T, f *fixture, payload, role object) {
	t.Helper()
	payload["ticket"] = rand.Text()
	f.call(t, changePath, payload, 409)
	payload["requestKey"] = rand.Text()
	f.call(t, changePath, payload, 410)
	role["description"] = "取代原角色"
	f.call(t, "hcm/roles/change", role, 409)
	role["requestKey"] = rand.Text()
	f.call(t, "hcm/roles/change", role, 410)
}
