// 人事列表复用选账、原文校验、受控错误及最外层人事安全日志。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// ListPersonnelEntries 仅接收员工入职查询。
func (s *Platform) ListPersonnelEntries(ctx context.Context, in *api.PersonnelPageQuery) (*api.PersonnelPageReply, error) {
	return s.personnelPages(ctx, in, "ENTRY")
}

// ListPersonnelMoves 仅接收员工异动查询。
func (s *Platform) ListPersonnelMoves(ctx context.Context, in *api.PersonnelPageQuery) (*api.PersonnelPageReply, error) {
	return s.personnelPages(ctx, in, "MOVE")
}

// ListPersonnelExits 仅接收员工离职查询。
func (s *Platform) ListPersonnelExits(ctx context.Context, in *api.PersonnelPageQuery) (*api.PersonnelPageReply, error) {
	return s.personnelPages(ctx, in, "EXIT")
}

// personnelPages 分类由绑定固定，不接受调用人声明。
func (s *Platform) personnelPages(ctx context.Context, in *api.PersonnelPageQuery, kind string) (*api.PersonnelPageReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelPageReply, error) {
		return w.PersonnelPages(ctx, kind, in)
	})
}
