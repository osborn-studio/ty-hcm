// 联验受保护角色关联失效时的接口行为。
package server_test

import (
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestAdminCatalogHTTP 菜单和权限本身未删除，任一授权关系断开仍应立即收权。
func TestAdminCatalogHTTP(t *testing.T) {
	for _, link := range []string{"role", "menu"} {
		t.Run(link, func(t *testing.T) {
			f := start(t)
			f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
			ctx := viewer.NewSystemViewerContext(t.Context())
			checkProfile(t, f, "ACTIVE", "独立测试账套")
			// 两种情形都保留平台角色与 HR 扩展。
			if link == "role" {
				f.db.Client.RolePermission.Update().SetStatus("OFF").ExecX(ctx)
			} else {
				f.db.Client.PermissionMenu.Delete().ExecX(ctx)
			}
			checkProfile(t, f, "UNASSIGNED", "")
			f.call(t, "hcm/roles", nil, 403)
		})
	}
}
