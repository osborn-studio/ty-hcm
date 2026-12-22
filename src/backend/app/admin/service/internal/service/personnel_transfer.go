// 调店与跨雇主转移只经已认证工作流办理。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelTransfer 独立发起调动或承接单店暂存。
func (s *Platform) CreatePersonnelTransfer(ctx context.Context, in *api.PersonnelTransferRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateTransfer(ctx, in) })
}

// PublishPersonnelTransferRule 独立发布调动规则，不从入职授权推断审批人。
func (s *Platform) PublishPersonnelTransferRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FixedRule, error) { return w.PublishTransferRule(ctx, in) })
}
