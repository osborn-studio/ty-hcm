// 离职使用独立的固定审批入口。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelExit 以核定末日和离职来源发起。
func (s *Platform) CreatePersonnelExit(ctx context.Context, in *api.PersonnelExitRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateExit(ctx, in) })
}

// PublishPersonnelExitRule 独立配置离职规则。
func (s *Platform) PublishPersonnelExitRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FixedRule, error) { return w.PublishExitRule(ctx, in) })
}
