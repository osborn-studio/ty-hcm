// 直接办理异动共用人事请求校验、限流和安全日志。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// CreatePersonnelMove 仅从当前选账会话取得企业和办理人。
func (s *Platform) CreatePersonnelMove(ctx context.Context, in *api.PersonnelMoveRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) { return w.CreateMove(ctx, in) })
}

// ReadPersonnelMovePay 只有核实原人并写入查看事件后才返回金额。
func (s *Platform) ReadPersonnelMovePay(ctx context.Context, in *api.PersonnelMovePayQuery) (*api.PersonnelMovePayReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelMovePayReply, error) { return w.MovePay(ctx, in) })
}
