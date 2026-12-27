// 通过人事统一鉴权和受控追踪访问资料权限。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// ReadStewards 核实当前会话、原始请求及锁内权限。
func (s *Platform) ReadStewards(ctx context.Context, in *api.StewardQuery) (*api.StewardList, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.StewardList, error) { return w.ReadStewards(ctx, in) })
}

// SetStewards 核实当前会话、原始请求及锁内权限。
func (s *Platform) SetStewards(ctx context.Context, in *api.StewardChange) (*api.StewardList, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.StewardList, error) { return w.SetStewards(ctx, in) })
}

// ReadFieldMatrix 核实当前会话、原始请求及锁内权限。
func (s *Platform) ReadFieldMatrix(ctx context.Context, in *api.FieldScope) (*api.FieldPreview, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FieldPreview, error) { return w.ReadFieldMatrix(ctx, in) })
}

// PreviewFieldMatrix 核实当前会话、原始请求及锁内权限。
func (s *Platform) PreviewFieldMatrix(ctx context.Context, in *api.FieldChange) (*api.FieldPreview, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FieldPreview, error) { return w.PreviewFieldMatrix(ctx, in) })
}

// SaveFieldMatrix 核实当前会话、原始请求及锁内权限。
func (s *Platform) SaveFieldMatrix(ctx context.Context, in *api.FieldChange) (*api.FieldPreview, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FieldPreview, error) { return w.SaveFieldMatrix(ctx, in) })
}

// FieldHistory 核实当前会话、原始请求及锁内权限。
func (s *Platform) FieldHistory(ctx context.Context, in *api.FieldHistoryQuery) (*api.FieldHistoryPage, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FieldHistoryPage, error) { return w.FieldHistory(ctx, in) })
}

// FieldNotices 核实当前会话、原始请求及锁内权限。
func (s *Platform) FieldNotices(ctx context.Context, in *api.StewardQuery) (*api.FieldNoticeList, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FieldNoticeList, error) { return w.FieldNotices(ctx, in) })
}
