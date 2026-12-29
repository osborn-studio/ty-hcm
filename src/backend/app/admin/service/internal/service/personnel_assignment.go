// 兼岗和支援由经办人选择岗位，原占用和实际工作由服务端核对。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelAssignment 复用正式原单的鉴权、幂等和受控错误处理。
func (s *Platform) CreatePersonnelAssignment(ctx context.Context, in *api.PersonnelAssignmentRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateAssignment(ctx, in) })
}

// PreviewPersonnelAssignmentEnd 只读返回提前结束的原止日和退额范围。
func (s *Platform) PreviewPersonnelAssignmentEnd(ctx context.Context, in *api.PersonnelAssignmentEndRequest) (*api.PersonnelAssignmentEndPreview, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelAssignmentEndPreview, error) {
		return w.PreviewAssignmentEnd(ctx, in)
	})
}

// CreatePersonnelAssignmentEnd 提前结束兼岗或支援，仍走正式审批和唯一执行。
func (s *Platform) CreatePersonnelAssignmentEnd(ctx context.Context, in *api.PersonnelAssignmentEndRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) {
		return w.CreateAssignmentEnd(ctx, in)
	})
}
