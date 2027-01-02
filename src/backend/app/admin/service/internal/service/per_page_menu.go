// 新版人事导航只组合当前获准的页面，详情在花名册内打开。
package service

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// pageMenu 普通会话保留原目录，专用会话必须有当前可见的本人单据。
func (s *Platform) pageMenu(ctx context.Context) (*api.Routes, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil && !errors.Is(err, identity.ErrUnauthenticated) {
		return nil, failure(err)
	}
	entries, e := s.auth.EntryList(ctx, token(ctx))
	if e != nil && !errors.Is(e, identity.ErrUnauthenticated) {
		return nil, failure(e)
	}
	// 本人入口不能换取普通会话的菜单和账套。
	mine := pageRoute("MyEntry", "/app/my-entry", "我的入职")
	if err != nil {
		return s.entryMenu(ctx, mine, len(entries), err)
	}
	root, err := s.pageRoot(ctx, a)
	if err != nil {
		return nil, err
	}
	addSelfMenus(root, mine, len(entries), s.profileOpen())
	return &api.Routes{Items: []*api.Route{root}}, nil
}

// pageRoot 未选账不发企业业务入口，资料权限仅依当前任期。
func (s *Platform) pageRoot(ctx context.Context, a identity.Actor) (*api.Route, error) {
	codes, err := s.directoryCodes(ctx, a)
	if err != nil {
		return nil, dirFailure(err)
	}
	root := s.navigation(codes)
	if !a.SelectionEnabled || !a.ContextCurrent() || a.MembershipID == 0 {
		return root, nil
	}
	// 有独立配置资格的人可在角色管理之后进入资料权限。
	access := directory.SelfAccess{Store: s.roles, User: a}
	if err = fieldSettingsRoute(ctx, access, a, root); err != nil {
		return nil, err
	}
	return finishPageMenu(ctx, access, root, rulesEditor(a, codes))
}

// rulesEditor 与审批规则接口相同的配置资格：管理员，并且能维护用户和角色。
func rulesEditor(a identity.Actor, codes []string) bool {
	return a.Admin && directory.Allowed(codes, "user", true) && directory.Allowed(codes, "role", true)
}

// finishPageMenu 分组后再追加当前可见的员工关系和组织待办入口。
func finishPageMenu(ctx context.Context, access directory.SelfAccess, root *api.Route, rules bool) (*api.Route, error) {
	groupFieldMenu(root)
	menus, err := access.PageMenus(ctx, rules)
	if err != nil && !errors.Is(err, roles.ErrForbidden) {
		return nil, personnelFailure(err)
	}
	if menus != nil {
		addPageMenus(root, *menus)
	}
	return root, nil
}

// pageRoute 只允许内部声明的固定路径。
func pageRoute(name, path, title string) *api.Route {
	return &api.Route{Name: name, Path: path, Component: path + "/index", Meta: &api.RouteMeta{Title: title}}
}

// addOrgDesk 工作台换成人事清单以后，组织变更另给一页，排在组织和岗位后面。工作台没有换掉的人不重复给。
func addOrgDesk(root *api.Route, m map[string]bool) {
	home := slices.IndexFunc(root.Children, func(row *api.Route) bool { return row.Name == "WorkspaceHome" })
	if home < 0 || !m["Desk"] || !m["OrgDesk"] {
		return
	}
	at := home
	for i, row := range root.Children {
		// 没有这两页时排在工作台前面。
		if row.Name == "OrgUnitManagement" || row.Name == "PositionManagement" {
			at = i + 1
		}
	}
	root.Children = slices.Insert(root.Children, at, pageRoute("OrganizationDesk", "/app/opm/org_desk", "组织待办"))
}

// addPageMenus 工作台分三页，员工关系隐藏未获准的入口。
func addPageMenus(root *api.Route, m map[string]bool) {
	addOrgDesk(root, m)
	for _, row := range root.Children {
		if row.Name == "WorkspaceHome" && m["Desk"] {
			row.Children = []*api.Route{pageRoute("PersonnelPending", row.Path+"/pending", "我的待办"), pageRoute("PersonnelMine", row.Path+"/mine", "我发起的"), pageRoute("PersonnelHandled", row.Path+"/handled", "我已办理")}
			row.Component, row.Redirect = "", row.Children[0].Path
		}
	}
	// 花名册保留原路径，详情不再是路由。
	group := &api.Route{Name: "PersonnelRelations", Path: "/app/relations", Meta: &api.RouteMeta{Title: "员工关系"}}
	for _, row := range []*api.Route{personnelRoutePair()[0], pageRoute("PersonnelEntry", "/app/personnel/entry", "员工入职"), pageRoute("PersonnelMove", "/app/personnel/move", "员工异动"), pageRoute("PersonnelExit", "/app/personnel/exit", "员工离职")} {
		if m[row.Name[len("Personnel"):]] {
			group.Children = append(group.Children, row)
		}
	}
	if len(group.Children) > 0 {
		group.Redirect = group.Children[0].Path
		root.Children = append(root.Children, group)
	}
}

// entryOnlyMenu 专用会话仅开放本人入口，首页落在第一个可用的入口。
func entryOnlyMenu(rows []*api.Route, err error) (*api.Routes, error) {
	if len(rows) == 0 {
		return nil, failure(err)
	}
	first := rows[0]
	root := &api.Route{Name: "EntryHome", Path: "/app", Component: "BasicLayout", Redirect: first.Path, Children: rows, Meta: &api.RouteMeta{Title: first.Meta.Title}}
	return &api.Routes{Items: []*api.Route{root}}, nil
}

// groupFieldMenu 仅有负责人资格时父级只作分组，不增加角色数据的入口。
func groupFieldMenu(root *api.Route) {
	n := len(root.Children)
	if n == 0 || root.Children[n-1].Name != "PersonnelFieldSettings" {
		return
	}
	fields := root.Children[n-1]
	group := &api.Route{Name: "RoleManagement", Path: "/app/roles", Redirect: fields.Path, Meta: &api.RouteMeta{Title: "角色管理"}, Children: []*api.Route{fields}}
	// 原角色页保留路径、组件和首页优先级。
	for i, row := range root.Children[:n-1] {
		if row.Name == "RoleManagement" {
			row.Name = "RoleManagementList"
			group.Redirect = row.Path
			group.Children = []*api.Route{row, fields}
			root.Children[i], root.Children = group, root.Children[:n-1]
			return
		}
	}
	root.Children[n-1] = group
}
