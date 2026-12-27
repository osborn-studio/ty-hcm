// 工作台详情复用当前登录和审批核看，不单独开放外部路由。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// PersonnelDeskProgress 在服务端读取可见进度，不能由调用方指定审批身份、核看结果或可办动作。
func (s *Platform) PersonnelDeskProgress(ctx context.Context, id int64) (per.DeskProgress, error) {
	w, err := s.workflow(ctx, "PER")
	if err != nil {
		return per.DeskProgress{}, err
	}
	// 与原审批入口共用旧单收尾动作范围，读取失败不返回部分进度。
	if s.legacyDisabled {
		w.LegacyClosing = legacyClosing
	}
	// 工作台会在锁内预演送审，与正式预览一样要求当前修订的七项核验。
	checkEntryMaterials(&w, &api.PersonnelApprovalAction{Action: "SUBMIT"})
	out, err := approvedCall(ctx, w, func(w directory.Workflow) (*per.DeskProgress, error) {
		v, e := directory.CurrentDeskProgress(ctx, w, id)
		return &v, e
	})
	if err != nil {
		return per.DeskProgress{}, err
	}
	return *out, nil
}
