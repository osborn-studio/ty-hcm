// 企业角色仅在已开通的完整组织内办理。登录身份和管理范围均由服务端确定。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/roletemplate"
)

// enterpriseActor 要求初始账套和所有启用账套的共同管理资格。
func (s *Platform) enterpriseActor(ctx context.Context) (roles.Actor, error) {
	if !s.BooksEnabled() {
		return roles.Actor{}, roles.ErrForbidden
	}
	a, err := s.admin(ctx)
	a.RequireShared = true
	return a, err
}

// ListDefinitions 读取业务角色版本，目录行的组合版本仍用于通用权限树。
func (s *Platform) ListDefinitions(ctx context.Context, in *api.RoleFilter) (*api.RoleList, error) {
	a, err := s.enterpriseActor(ctx)
	if err != nil {
		return nil, failure(err)
	}
	return s.definitionList(ctx, a, in)
}

// PreviewDefinition 同时核对成员、预约与流程引用。
func (s *Platform) PreviewDefinition(ctx context.Context, in *api.RoleChange) (*api.RoleImpact, error) {
	a, err := s.enterpriseActor(ctx)
	if err != nil {
		return nil, failure(err)
	}
	p, err := s.roles.Preview(ctx, a, toChange(in))
	if err != nil {
		return nil, failure(err)
	}
	return &api.RoleImpact{Row: toRole(p.Row), Members: int64(p.Members), Rules: int64(p.Rules),
		Tasks: int64(p.Tasks), GuardVersion: p.GuardVersion}, nil
}

// ApplyDefinition 复核预览及配置版本后提交原角色事务。
func (s *Platform) ApplyDefinition(ctx context.Context, in *api.RoleChange) (*api.Role, error) {
	a, err := s.enterpriseActor(ctx)
	if err != nil {
		return nil, failure(err)
	}
	r, err := s.roles.Change(ctx, a, toChange(in))
	if err != nil {
		return nil, failure(err)
	}
	return toRole(r), nil
}

// ReadTemplate 当前版本与默认依据均按企业和稳定编码核对。
func (s *Platform) ReadTemplate(ctx context.Context, in *api.TemplateQuery) (*api.RoleTemplate, error) {
	a, err := s.enterpriseActor(ctx)
	if err != nil {
		return nil, failure(err)
	}
	out, err := roletemplate.New(s.roles, a).Read(ctx, in.GetRoleId())
	return out, failure(err)
}

// PreviewTemplate 锁内计算核准目录和受影响范围，预览只保存短期摘要。
func (s *Platform) PreviewTemplate(ctx context.Context, in *api.TemplateChange) (*api.TemplateImpact, error) {
	return s.templateChange(ctx, in, false)
}

// ApplyTemplate 同一次事务校验审批版本、原有授权与在途引用。
func (s *Platform) ApplyTemplate(ctx context.Context, in *api.TemplateChange) (*api.TemplateImpact, error) {
	return s.templateChange(ctx, in, true)
}

// templateChange 预览和确认使用同一业务路径。
func (s *Platform) templateChange(ctx context.Context, in *api.TemplateChange, write bool) (*api.TemplateImpact, error) {
	a, err := s.enterpriseActor(ctx)
	if err != nil {
		return nil, failure(err)
	}
	out, err := roletemplate.New(s.roles, a).Change(ctx, in, write)
	return out, failure(err)
}
