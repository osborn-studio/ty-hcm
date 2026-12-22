// 身份更正使用单独的批准资格与核准来源。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelResolution 请求中只能选择核准原件。
func (s *Platform) CreatePersonnelResolution(ctx context.Context, in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateResolution(ctx, in) })
}

// PublishPersonnelResolutionRule 发布单独的身份核准流程。
func (s *Platform) PublishPersonnelResolutionRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FixedRule, error) { return w.PublishResolutionRule(ctx, in) })
}
