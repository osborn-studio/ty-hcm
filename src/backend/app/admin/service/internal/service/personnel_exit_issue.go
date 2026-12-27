// 正式离职入口沿用选账会话、人事统一限流、参数和错误码。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// IssuePersonnelExit 旧核准来源接口仍按原停用清单处理。
func (s *Platform) IssuePersonnelExit(ctx context.Context, in *api.PersonnelExitIssue) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.IssueExit(ctx, in) })
}
