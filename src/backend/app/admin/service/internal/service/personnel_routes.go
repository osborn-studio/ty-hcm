// 已选账用户的只读名册入口。无人员权限时保留工作台及所有既有菜单。
package service

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// personnelNavigation 只在当前账套、当前会话的新版导航请求中重核。
func (s *Platform) personnelNavigation(ctx context.Context, a identity.Actor, root *api.Route) (*api.Routes, error) {
	out := &api.Routes{Items: []*api.Route{root}}
	if !s.Workspace() || !a.SelectionEnabled || !a.ContextCurrent() || a.MembershipID == 0 || !personnelEntryV1(ctx) {
		return out, nil
	}
	// 每个请求独立判定，拒绝不影响其余菜单，查询故障沿用服务错误。
	access := directory.SelfAccess{Store: s.roles, User: a}
	if err := fieldSettingsRoute(ctx, access, a, root); err != nil {
		return nil, err
	}
	caps, err := access.PersonnelEntry(ctx)
	if errors.Is(err, roles.ErrForbidden) {
		return out, nil
	}
	if err != nil {
		return nil, personnelFailure(err)
	}
	// 只接受当前有效的专用项，不从通用动作推导。
	if len(caps.RosterEntries) > 0 && a.ContextCurrent() {
		root.Children = append(root.Children, personnelRoutePair()...)
	}
	return out, nil
}

// personnelRoutePair 详情只作内存引用的路由匹配，保留原首页。
func personnelRoutePair() []*api.Route {
	hidden := true
	const path = "/app/personnel"
	return []*api.Route{
		{Name: "PersonnelRoster", Path: path, Component: path + "/index", Meta: &api.RouteMeta{Title: "花名册", Icon: "lucide:users"}},
		{Name: "PersonnelDetail", Path: path + "/detail/:ref", Component: path + "/detail/index", Meta: &api.RouteMeta{Title: "员工详情", HideInMenu: &hidden}},
	}
}

// fieldSettingsRoute 资料权限菜单只依据配置资格，缺该资格不影响其他入口。
func fieldSettingsRoute(ctx context.Context, access directory.SelfAccess, a identity.Actor, root *api.Route) error {
	show, err := access.CanManageFields(ctx)
	if err != nil && !errors.Is(err, roles.ErrForbidden) {
		return personnelFailure(err)
	}
	if show && a.ContextCurrent() {
		root.Children = append(root.Children, &api.Route{Name: "PersonnelFieldSettings", Path: "/app/roles/personnel-fields", Component: "/app/roles/personnel-fields/index", Meta: &api.RouteMeta{Title: "资料权限", Icon: "lucide:shield-check"}})
	}
	return nil
}
