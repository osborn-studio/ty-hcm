// 调动以单独表单和独立范围进入现有人事审批。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
)

// PublishTransferRule 固定调动规则，不混用普通人事异动的审批窗口。
func (w Workflow) PublishTransferRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return w.publishPersonnel(ctx, in, "transfer")
}

// CreateTransfer 仅当前门店有调出资格的经办人可访问受控来源。
func (w Workflow) CreateTransfer(ctx context.Context, in *api.PersonnelTransferRequest) (*api.PersonnelApprovalReceipt, error) {
	if in == nil {
		return nil, ErrInvalid
	}
	q := &api.PersonnelTermRequest{ObjectId: in.ObjectId, SourceKey: in.SourceKey, SourceVersion: in.SourceVersion, Axis: "TRANSFER", EffectiveOn: in.EffectiveOn, RequestId: in.RequestId}
	if in.DraftCaseId == "" {
		return w.createPersonnelTerm(ctx, q)
	}
	id, err := per.RecordID(in.DraftCaseId)
	if err != nil {
		return nil, ErrInvalid
	}
	return w.acceptTransfer(ctx, id, in, q)
}

// acceptTransfer 承接和原单确认使用相同的账号、企业及修订锁。
func (w Workflow) acceptTransfer(ctx context.Context, id int64, in *api.PersonnelTransferRequest, q *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, true, func(x *workSession) error {
		var err error
		out, err = x.createTransfer(in, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// createTransfer 承接申请另查原单，不能用原经办人的资格办理。
func (x *workSession) createTransfer(in *api.PersonnelTransferRequest, q *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	t, err := x.termTicket(q)
	if err != nil {
		return nil, err
	}
	return t.takeTransfer(in)
}
