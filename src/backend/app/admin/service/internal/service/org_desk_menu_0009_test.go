// 组织待办只补给工作台已被人事清单占用的人，其他人的菜单一项不变。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/identity"
)

// deskRoot0009 与正式导航相同的顺序：目录页在前，工作台和账套在后。
func deskRoot0009(names ...string) *api.Route {
	root := &api.Route{Name: "Directory", Path: "/app"}
	for _, name := range names {
		root.Children = append(root.Children, &api.Route{Name: name, Path: "/app/" + name})
	}
	return root
}

// TestORGDesk0009MenuPeople 只管组织、只管人事、两样都管、都不管四种人的菜单。
func TestORGDesk0009MenuPeople(t *testing.T) {
	for _, v := range []struct {
		who  string          // 哪种人
		has  map[string]bool // 后端核出的资格
		want []string        // 下发的顶层菜单
	}{
		{"只管组织", map[string]bool{"OrgDesk": true}, []string{"OrgUnitManagement", "PositionManagement", "UserManagement", "WorkspaceHome", "EnterpriseBooks"}},
		{"只管人事", map[string]bool{"Desk": true}, []string{"OrgUnitManagement", "PositionManagement", "UserManagement", "WorkspaceHome", "EnterpriseBooks"}},
		{"两样都管", map[string]bool{"Desk": true, "OrgDesk": true}, []string{"OrgUnitManagement", "PositionManagement", "OrganizationDesk", "UserManagement", "WorkspaceHome", "EnterpriseBooks"}},
		{"都不管", map[string]bool{}, []string{"OrgUnitManagement", "PositionManagement", "UserManagement", "WorkspaceHome", "EnterpriseBooks"}},
	} {
		root := deskRoot0009("OrgUnitManagement", "PositionManagement", "UserManagement", "WorkspaceHome", "EnterpriseBooks")
		addPageMenus(root, v.has)
		require.Equal(t, v.want, routeNames0003(root.Children), v.who)
	}
}

// TestORGDesk0009MenuPlace 没有组织和岗位页时排在工作台前面，登录落点不变。
func TestORGDesk0009MenuPlace(t *testing.T) {
	root := deskRoot0009("WorkspaceHome", "EnterpriseBooks")
	root.Redirect = "/app/WorkspaceHome"
	addPageMenus(root, map[string]bool{"Desk": true, "OrgDesk": true})
	require.Equal(t, []string{"OrganizationDesk", "WorkspaceHome", "EnterpriseBooks"}, routeNames0003(root.Children))
	require.Equal(t, "/app/WorkspaceHome", root.Redirect)
}

// TestORGDesk0009MenuRoute 路径和名字固定，不带单据和人员信息。
func TestORGDesk0009MenuRoute(t *testing.T) {
	root := deskRoot0009("OrgUnitManagement", "WorkspaceHome")
	addPageMenus(root, map[string]bool{"Desk": true, "OrgDesk": true})
	row := root.Children[1]
	require.Equal(t, "/app/opm/org_desk", row.Path)
	require.Equal(t, "/app/opm/org_desk/index", row.Component)
	require.Equal(t, "组织待办", row.Meta.Title)
	require.Empty(t, row.Children)
}

// TestORGDesk0009MenuRules 规则配置资格与规则接口一致，缺管理员身份或任一项维护权限都不算。
func TestORGDesk0009MenuRules(t *testing.T) {
	all := []string{"directory:user:read", "directory:user:write", "directory:role:read", "directory:role:write"}
	require.True(t, rulesEditor(identity.Actor{Admin: true}, all))
	require.False(t, rulesEditor(identity.Actor{}, all))
	require.False(t, rulesEditor(identity.Actor{Admin: true}, all[:2]))
	require.False(t, rulesEditor(identity.Actor{Admin: true}, all[2:]))
}
