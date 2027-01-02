package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// ReadAccess 有完整用户及角色经办权限才可打开授权面板。
func (s *Platform) ReadAccess(ctx context.Context, q *api.AccessQuery) (*api.AccessPanel, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := u.ReadAccess(ctx, q.GetUserId())
	return out, editorError(err)
}

// PreviewDirect 仅显示当前变更影响，不提供模拟通行凭证。
func (s *Platform) PreviewDirect(ctx context.Context, q *api.DirectChange) (*api.DirectImpact, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	out, _, err := u.ChangeDirect(ctx, q, false)
	return out, editorError(err)
}

// ApplyDirect 核对原审批、选账和影响版本后受理。
func (s *Platform) ApplyDirect(ctx context.Context, q *api.DirectChange) (*api.DirectReceipt, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	_, out, err := u.ChangeDirect(ctx, q, true)
	// 没有编号的回执表示只存了申请，不能按授予成功返回。
	if err == nil && out.GetId() == 0 {
		return nil, scopeError(grantbasis.ErrHeld)
	}
	return out, editorError(err)
}

// Simulate 只查询指定账号的可解释结果。
func (s *Platform) Simulate(ctx context.Context, q *api.AccessSimulation) (*api.AccessDecision, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := u.Simulate(ctx, q)
	return out, editorError(err)
}

// ListMyAccess 个人业务事项不依赖后台角色。
func (s *Platform) ListMyAccess(ctx context.Context, _ *api.Empty) (*api.MyAccess, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, failure(err)
	}
	out, err := (directory.SelfAccess{Store: s.roles, User: a}).List(ctx)
	return out, editorError(err)
}

// UseAccess 请求只提供案例编号，其余业务事实由服务端读取。
func (s *Platform) UseAccess(ctx context.Context, q *api.AccessRequest) (*api.AccessResult, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, failure(err)
	}
	out, err := (directory.SelfAccess{Store: s.roles, User: a}).Use(ctx, q.GetCaseId())
	return out, editorError(err)
}
