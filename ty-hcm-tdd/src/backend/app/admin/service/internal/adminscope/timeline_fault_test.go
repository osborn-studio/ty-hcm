// 管理时段依赖故障验收：任一批量读取失败均返回受控错误且不泄露部分窗口。
package adminscope_test

import (
	"context"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// timelineFaultCases 为企业、预设、目录、身份和区间证据的每个读取模型注入故障。
var timelineFaultCases = []faultCase{
	{name: "企业", model: func(c *ent.Client, i ent.Interceptor) { c.Tenant.Intercept(i) }},
	{name: "平台角色", model: func(c *ent.Client, i ent.Interceptor) { c.Role.Intercept(i) }},
	{name: "角色扩展", model: func(c *ent.Client, i ent.Interceptor) { c.HcmRoleProfile.Intercept(i) }},
	{name: "账套", model: func(c *ent.Client, i ent.Interceptor) { c.HcmBook.Intercept(i) }},
	{name: "分配", model: func(c *ent.Client, i ent.Interceptor) { c.HcmAssignment.Intercept(i) }},
	{name: "权限目录", model: func(c *ent.Client, i ent.Interceptor) { c.Permission.Intercept(i) }},
	{name: "菜单目录", model: func(c *ent.Client, i ent.Interceptor) { c.Menu.Intercept(i) }},
	{name: "权限菜单关联", model: func(c *ent.Client, i ent.Interceptor) { c.PermissionMenu.Intercept(i) }},
	{name: "角色权限关联", model: func(c *ent.Client, i ent.Interceptor) { c.RolePermission.Intercept(i) }},
	{name: "授权", model: func(c *ent.Client, i ent.Interceptor) { c.HcmGrant.Intercept(i) }},
	{name: "成员范围", model: func(c *ent.Client, i ent.Interceptor) { c.HcmMemberScope.Intercept(i) }},
	{name: "成员", model: func(c *ent.Client, i ent.Interceptor) { c.Membership.Intercept(i) }},
	{name: "人员关联", model: func(c *ent.Client, i ent.Interceptor) { c.HcmPersonBinding.Intercept(i) }},
	{name: "成员角色", model: func(c *ent.Client, i ent.Interceptor) { c.MembershipRole.Intercept(i) }},
	{name: "账号", model: func(c *ent.Client, i ent.Interceptor) { c.User.Intercept(i) }},
	{name: "主凭据", model: func(c *ent.Client, i ent.Interceptor) { c.UserCredential.Intercept(i) }},
	{name: "失效版本", model: func(c *ent.Client, i ent.Interceptor) { c.HcmAccountEpoch.Intercept(i) }},
}

// TestTimelineFault 所有依赖读取失败都保留底层原因，对外只返回固定分类。
func TestTimelineFault(t *testing.T) {
	boom := errors.New("模拟时段读取故障")
	each(t, timelineFaultCases, func(c faultCase) string { return c.name }, func(t *testing.T, c faultCase) {
		f := newTimeline(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.model(f.client, ent.InterceptFunc(func(ent.Querier) ent.Querier {
			return ent.QuerierFunc(func(context.Context, ent.Query) (ent.Value, error) { return nil, boom })
		}))
		got, err := f.timeline()
		expect(t, err, adminscope.ErrUnavailable)
		if len(got) != 0 || !errors.Is(err, boom) || err.Error() != adminscope.ErrUnavailable.Error() {
			t.Fatalf("故障处理不符 %+v %v", got, err)
		}
	})
}
