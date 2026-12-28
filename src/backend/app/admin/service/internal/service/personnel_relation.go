// 在原工作办理转全职，沿用原试用安排与已占名额。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelRelation 复用正式原单的鉴权、幂等和受控错误处理。
func (s *Platform) CreatePersonnelRelation(ctx context.Context, in *api.PersonnelRelationRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateRelation(ctx, in) })
}
