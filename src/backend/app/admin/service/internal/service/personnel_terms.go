// 按原工作流保护异动来源和独立规则发布。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelTerm 建立受控来源的转正、晋级或调薪交接申请。
func (s *Platform) CreatePersonnelTerm(ctx context.Context, in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateTerm(ctx, in) })
}

// PublishPersonnelTermRule 独立发布异动规则，不从入职授权推断审批人。
func (s *Platform) PublishPersonnelTermRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FixedRule, error) { return w.PublishTermRule(ctx, in) })
}
