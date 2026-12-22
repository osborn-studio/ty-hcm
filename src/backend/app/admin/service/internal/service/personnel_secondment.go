// 借调和兼职的服务端入口复用人事工作流与审批版本。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelSecondment 根据受控核准编号登记支援或兼职。
func (s *Platform) CreatePersonnelSecondment(ctx context.Context, in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateSecondment(ctx, in) })
}

// PublishPersonnelSecondmentRule 与调动及入职分别发布审批规则。
func (s *Platform) PublishPersonnelSecondmentRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FixedRule, error) { return w.PublishSecondmentRule(ctx, in) })
}
