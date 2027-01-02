// 正式日名册只接收观察条件与不透明行键，导出原批沿用既有进度和领取入口。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dailyVault 只从当前认证的企业取得密文仓储。
func (s *Platform) dailyVault(a directory.SelfAccess) data.SecretRepo {
	if s.Materials == nil {
		return data.SecretRepo{}
	}
	return s.Materials(int64(a.User.TenantID))
}

// ListDaily 只允许提交名册查询条件。
func (s *Platform) ListDaily(ctx context.Context, in *api.DailyRosterRequest) (*api.DailyRosterReply, error) {
	return s.dailyCall(ctx, in, false)
}

// DetailDaily 必须按本次页面的同一筛选及快照定位原工作。
func (s *Platform) DetailDaily(ctx context.Context, in *api.DailyRosterRequest) (*api.DailyRosterReply, error) {
	return s.dailyCall(ctx, in, true)
}

// RevealDaily 点一次「查看」只给一项完整内容，定位必须和打开详情时相同。
func (s *Platform) RevealDaily(ctx context.Context, in *api.DailyRevealRequest) (*api.DailyRevealReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.DailyRevealReply, error) {
		q := in.Target
		if q == nil || q.Key == "" || q.Snapshot == "" || q.RequestId != "" || len(q.Fields) > 0 || q.AccessOnly || !directory.MaskedItem(in.Item) {
			return nil, roles.ErrInvalid
		}
		return a.RevealDaily(ctx, in, s.dailyVault(a))
	})
}

// dailyCall 共用正式登录、限流及严格正文核对。
func (s *Platform) dailyCall(ctx context.Context, in *api.DailyRosterRequest, detail bool) (*api.DailyRosterReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.DailyRosterReply, error) {
		if (in.Key != "") != detail || in.RequestId != "" || len(in.Fields) > 0 {
			return nil, roles.ErrInvalid
		}
		// 检查不构造资料仓储，也不接收列表请求。
		if in.AccessOnly {
			if !detail || in.Snapshot == "" {
				return nil, roles.ErrInvalid
			}
			return a.Daily(ctx, in, data.SecretRepo{})
		}
		return a.Daily(ctx, in, s.dailyVault(a))
	})
}

// ExportDaily 只接受同一名册快照的原筛选和明确选择的列。
func (s *Platform) ExportDaily(ctx context.Context, in *api.DailyRosterRequest) (*api.PersonnelExportReply, error) {
	return exportCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelExportReply, error) {
		if in.AccessOnly || in.Key != "" || in.RequestId == "" || in.Snapshot == "" {
			return nil, roles.ErrInvalid
		}
		e := directory.DailyExport{Query: directory.DailyRequest(in), Fields: in.Fields}
		return a.CreateDaily(ctx, directory.DailyOrder{ID: in.RequestId, Export: e})
	})
}
