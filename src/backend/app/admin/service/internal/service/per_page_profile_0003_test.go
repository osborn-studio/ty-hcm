// 「我的资料」菜单只在接口可用时出现，普通会话和入职专用会话各按自己的条件追加。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/identity"
)

// servedProfile0003 模拟接口处理文件已经加入的平台。
type servedProfile0003 struct{}

// profileServed 与正式处理文件里的标记方法同名。
func (servedProfile0003) profileServed() {}

// routeNames0003 只取菜单名称，保持下发顺序。
func routeNames0003(rows []*api.Route) []string {
	out := []string{}
	for _, row := range rows {
		out = append(out, row.Name)
	}
	return out
}

// TestPERSelf0003MenuGate 正式构建已带接口，处理文件和选账模式缺一项都不显示菜单。
func TestPERSelf0003MenuGate(t *testing.T) {
	require.True(t, profileMenuOpen(&Platform{}, true))
	require.False(t, profileMenuOpen(servedProfile0003{}, false))
	require.True(t, profileMenuOpen(servedProfile0003{}, true))
	// 没有启用选账的平台在任何构建里都不显示。
	require.False(t, (&Platform{}).profileOpen())
}

// TestPERSelf0003MenuNormal 普通会话在接口可用后总有「我的资料」，有入职单据时两项并存。
func TestPERSelf0003MenuNormal(t *testing.T) {
	mine := pageRoute("MyEntry", "/app/my-entry", "我的入职")
	for _, v := range []struct {
		entries int      // 本人入职单据数
		open    bool     // 接口是否可用
		want    []string // 追加后的菜单
	}{
		{0, false, []string{"WorkspaceHome"}},
		{1, false, []string{"WorkspaceHome", "MyEntry"}},
		{0, true, []string{"WorkspaceHome", "MyProfile"}},
		{1, true, []string{"WorkspaceHome", "MyEntry", "MyProfile"}},
	} {
		root := &api.Route{Children: []*api.Route{{Name: "WorkspaceHome"}}}
		addSelfMenus(root, mine, v.entries, v.open)
		require.Equal(t, v.want, routeNames0003(root.Children))
	}
}

// TestPERSelf0003MenuEntry 专用会话按单据和在职工作分别追加，两样都没有时仍按未登录拒绝。
func TestPERSelf0003MenuEntry(t *testing.T) {
	mine := pageRoute("MyEntry", "/app/my-entry", "我的入职")
	for _, v := range []struct {
		entries int      // 本人入职单据数
		ready   bool     // 接口可用且已有在职工作
		want    []string // 下发的菜单
	}{
		{1, false, []string{"MyEntry"}},
		{1, true, []string{"MyEntry", "MyProfile"}},
		{0, true, []string{"MyProfile"}},
	} {
		got, err := entryOnlyMenu(entrySelfMenus(mine, v.entries, v.ready), identity.ErrUnauthenticated)
		require.NoError(t, err)
		require.Equal(t, v.want, routeNames0003(got.Items[0].Children))
		// 首页落在第一个可用的本人入口。
		require.Equal(t, got.Items[0].Children[0].Path, got.Items[0].Redirect)
	}
	_, err := entryOnlyMenu(entrySelfMenus(mine, 0, false), identity.ErrUnauthenticated)
	require.Error(t, err)
}

// TestPERSelf0003MenuRoute 菜单路径固定，不带任何人员信息。
func TestPERSelf0003MenuRoute(t *testing.T) {
	row := profileRoute()
	require.Equal(t, "/app/my-profile", row.Path)
	require.Equal(t, "我的资料", row.Meta.Title)
}
