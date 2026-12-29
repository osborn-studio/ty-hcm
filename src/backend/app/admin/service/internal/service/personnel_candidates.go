// 换审批人的只读服务在统一人事入口记录安全日志和认证结果。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// ListReassignmentCandidates 从登录态重建处置人及账套，不接收客户端指定的人选。
func (s *Platform) ListReassignmentCandidates(ctx context.Context, in *api.PersonnelReassignmentQuery) (*api.PersonnelReassignmentReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelReassignmentReply, error) {
		return w.ReassignmentCandidates(ctx, in)
	})
}
