// 档案合并与拆回只从已选择账套的正式人事入口受理。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// OpenPersonnelRecordPair 由服务端查实双方和原建档或合并修订。
func (s *Platform) OpenPersonnelRecordPair(ctx context.Context, in *api.RecordPairRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.OpenRecordPair(ctx, in) })
}

// InspectPersonnelRecordPair 核对时重新确定经办或当前任务范围。
func (s *Platform) InspectPersonnelRecordPair(ctx context.Context, in *api.RecordPairTarget) (*api.RecordPairInventory, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.RecordPairInventory, error) { return w.InspectRecordPair(ctx, in) })
}

// ReviewPersonnelRecordPair 使用同一原单进行预览或确认，调用结束清除临时输入。
func (s *Platform) ReviewPersonnelRecordPair(ctx context.Context, in *api.RecordPairReview) (*api.PersonnelApprovalReceipt, error) {
	if in != nil {
		defer func() { in.TemporaryNumber = "" }()
	}
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.ReviewRecordPair(ctx, in) })
}

// ReadPersonnelRecordIdentity 经办、审批各自登记核看，明文不进入普通清单。
func (s *Platform) ReadPersonnelRecordIdentity(ctx context.Context, in *api.RecordPairTarget) (*api.RecordIdentityView, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.RecordIdentityView, error) { return w.ReadRecordIdentity(ctx, in) })
}
