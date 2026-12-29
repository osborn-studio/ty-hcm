// 启用名单沿用统一登录、严格请求体、限流、错误和安全日志链。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TemplateOpening 下载已批准的在职录入表头。
func (s *Platform) TemplateOpening(ctx context.Context, in *api.OpeningTemplateRequest) (*api.OpeningTemplateReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.OpeningTemplateReply, error) {
		return a.OpeningTemplate(ctx, in)
	})
}

// ListOpening 原经办人只查询退回件，核对人按独立资格查询。
func (s *Platform) ListOpening(ctx context.Context, in *api.OpeningPageRequest) (*api.OpeningListReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.OpeningListReply, error) {
		return a.OpeningList(ctx, in)
	})
}

// DetailOpening 解封资料仓储始终由当前企业提供。
func (s *Platform) DetailOpening(ctx context.Context, in *api.OpeningPageRequest) (*api.OpeningDetailReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.OpeningDetailReply, error) {
		if s.Materials == nil {
			return nil, roles.ErrForbidden
		}
		return a.OpeningDetail(ctx, in, s.Materials(int64(a.User.TenantID)))
	})
}
