// 通用管理菜单及按钮权限通过同一份即时授权生成。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
)

// directoryPage 字段对应 Holo 的原组件路径。
type directoryPage struct {
	kind  string // 所需目录
	path  string // 管理路径
	name  string // 组件标识
	title string // 菜单标题
	icon  string // 菜单图标
}

// directoryPages 页面顺序也决定首个获准入口。
var directoryPages = []directoryPage{
	{"org", "/app/opm/org_unit", "OrgUnitManagement", "组织管理", "lucide:network"},
	{"position", "/app/opm/position", "PositionManagement", "岗位管理", "lucide:briefcase-business"},
	{"user", "/app/opm/user/list", "UserManagement", "用户管理", "lucide:users"},
	{"role", "/app/permission/role", "RoleManagement", "角色管理", "lucide:shield-check"},
}

// directoryMenu 未授权用户只能访问不含业务数据的首页。
func directoryMenu(codes []string) *api.Route {
	root := &api.Route{Name: "Directory", Path: "/app", Component: "BasicLayout", Meta: &api.RouteMeta{Title: "组织与权限", Icon: "lucide:building-2"}}
	for _, page := range directoryPages {
		if !directory.Allowed(codes, page.kind, false) {
			continue
		}
		root.Children = append(root.Children, &api.Route{Name: page.name, Path: page.path, Component: page.path + "/index", Meta: &api.RouteMeta{Title: page.title, Icon: page.icon}})
	}
	if len(root.Children) == 0 {
		root.Children = []*api.Route{{Name: "DirectoryWelcome", Path: "/app/welcome", Component: "/app/welcome/index", Meta: &api.RouteMeta{Title: "工作台", Icon: "lucide:layout-dashboard"}}}
	}
	root.Redirect = root.Children[0].Path
	return root
}

// landing 依据当前授权选择页面，禁止跳入旧系统写入入口。
func (s *Platform) landing(ctx context.Context, a identity.Actor) (string, error) {
	if s.Directory() == nil {
		return home(a), nil
	}
	codes, err := s.directoryCodes(ctx, a)
	if err != nil {
		return "", dirFailure(err)
	}
	// 没有账套可选时，选账页无法继续办理，改到本人资料。
	first, err := s.profileFirst(ctx, a)
	if err != nil {
		return "", err
	}
	if first {
		return profileRoute().Path, nil
	}
	return s.navigation(codes).Redirect, nil
}
