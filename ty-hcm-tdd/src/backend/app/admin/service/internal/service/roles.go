// 企业角色管理，外部请求不接受租户、操作者或授权标志。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 每次管理操作都重新验证登录态与当前管理能力。
func (s *Platform) admin(ctx context.Context) (roles.Actor, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return roles.Actor{}, err
	}
	if !a.ContextCurrent() || !a.Admin || a.TenantID == 0 || a.MembershipID == 0 {
		return roles.Actor{}, roles.ErrForbidden
	}
	// 预览和事务复验跟随本次选择，续期时仍是同一代次。
	actor := roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Admin: a.Admin, Epoch: a.Epoch, BookID: a.BookID}
	if a.SelectionEnabled {
		actor.Choice = a.Choice
		actor.SelectionEnabled = true
	}
	return actor, nil
}

// 只输出管理页面可见的角色字段。
func toRole(r roles.Row) *api.Role {
	return &api.Role{Id: r.ID, Name: r.Name, Code: r.Code, Description: r.Description, Kind: r.Kind, State: r.State, Version: r.Version}
}

// 预览与确认使用相同的映射。
func toChange(in *api.RoleChange) roles.Change {
	return roles.Change{Code: in.Code, ID: in.Id, Name: in.Name, Description: in.Description, Action: in.Action,
		RequestKey: in.RequestKey, Reason: in.Reason, ExpectedVersion: in.ExpectedVersion, GuardVersion: in.GuardVersion}
}

// ListRoles 按企业分页，租户来自当前成员。
func (s *Platform) ListRoles(ctx context.Context, in *api.RoleFilter) (*api.RoleList, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, failure(err)
	}
	a.RequireShared = s.BooksEnabled()
	return s.definitionList(ctx, a, in)
}

// definitionList 保持两代列表返回相同的企业版本，不允许旧路由读取跨账套明细。
func (s *Platform) definitionList(ctx context.Context, a roles.Actor, in *api.RoleFilter) (*api.RoleList, error) {
	rows, total, err := s.roles.List(ctx, a, roles.Filter{Page: in.Page, PageSize: in.PageSize, Query: in.Query})
	if err != nil {
		return nil, failure(err)
	}
	out := &api.RoleList{Total: int64(total)}
	for _, r := range rows {
		out.Items = append(out.Items, toRole(r))
	}
	return out, nil
}

// PreviewRole 只读检查，返回受影响的成员、规则和任务数量。
func (s *Platform) PreviewRole(ctx context.Context, in *api.RoleChange) (*api.RoleImpact, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, failure(err)
	}
	// 只保留已接通的单一办理路径。
	if s.Workspace() {
		return nil, moved()
	}
	p, err := s.roles.Preview(ctx, a, toChange(in))
	if err != nil {
		return nil, failure(err)
	}
	return &api.RoleImpact{Row: toRole(p.Row), Members: int64(p.Members), Rules: int64(p.Rules),
		Tasks: int64(p.Tasks), GuardVersion: p.GuardVersion}, nil
}

// ChangeRole 整合版只允许回查原受理记录。原版保持既有提交行为。
func (s *Platform) ChangeRole(ctx context.Context, in *api.RoleChange) (*api.Role, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, failure(err)
	}
	if s.Workspace() {
		r, found, readErr := s.roles.Received(ctx, a, toChange(in))
		if readErr != nil {
			return nil, failure(readErr)
		}
		if !found {
			return nil, moved()
		}
		return toRole(r), nil
	}
	r, err := s.roles.Change(ctx, a, toChange(in))
	if err != nil {
		return nil, failure(err)
	}
	return toRole(r), nil
}
