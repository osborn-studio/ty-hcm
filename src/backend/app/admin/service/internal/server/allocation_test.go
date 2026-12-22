// 通过独立 PostgreSQL 模式及实际 Kratos 路由验证转授边界。
package server_test

import "testing"

// 角色和成员共用分配办理入口，本人范围只读。
const (
	allocationPath    = "hcm/allocations"
	allocationPreview = allocationPath + "/preview"
	allocationChange  = allocationPath + "/change"
	allocationMine    = "hcm/my-scopes"
)

// TestAllocationAccessHTTP 管理账号缺少可转授目录不能访问，普通账号也不能使用管理接口。
func TestAllocationAccessHTTP(t *testing.T) {
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", "")
	f := start(t)
	f.call(t, allocationMine, nil, 401)
	path := allocationPath + "?roleId=2"
	f.call(t, path, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	// 平台管理员不能把管理资格等同于可转授范围。
	f.call(t, path, nil, 403)
	_, login := onboard(t, f)
	member := *f
	member.token = member.call(t, "login", login, 200)["access_token"].(string)
	member.call(t, path, nil, 403)
	member.call(t, allocationPreview, object{}, 403)
	member.call(t, allocationChange, object{}, 403)
}
