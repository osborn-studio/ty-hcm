// 审批请求使用当前选择的企业和账套，固定动作不接收外部操作者。
package service

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// approvalCall 复用登录、限流和敏感请求保护。
func approvalCall[T any](ctx context.Context, s *Platform, in proto.Message, run func(directory.Workflow) (*T, error)) (out *T, err error) {
	defer protectDraft(&out, &err)
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	w, err := s.workflow(ctx, "PER")
	if err != nil {
		return nil, err
	}
	// 原始 JSON 与消息一一相符，拒绝未知字段和查询参数。
	if !draftBody(ctx, in) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	w = s.deskRules(w)
	if s.legacyDisabled {
		if err = legacyAdmission(ctx, w, in); err != nil {
			return nil, err
		}
	}
	return approvedCall(ctx, w, run)
}

// deskRules 人事审批共用的启动设置，网页和 AI 只读待办按同一套规则判断。
func (s *Platform) deskRules(w directory.Workflow) directory.Workflow {
	if s.legacyDisabled {
		w.LegacyClosing = legacyClosing
	}
	w.ReviewCard = reviewCardReplacement
	return w
}

// approvedCall 通过登录、原文核验和旧入口准入后才运行原操作。
func approvedCall[T any](ctx context.Context, w directory.Workflow, run func(directory.Workflow) (*T, error)) (*T, error) {
	out, err := personnelDependency(ctx, func() (*T, error) { return run(w) })
	if err != nil {
		return nil, approvalError(err)
	}
	return out, nil
}

// approvalError 保留平台拒绝类别，数据库异常不回显内部细节。
func approvalError(err error) error {
	var conflict directory.MatterConflict
	var shortage directory.DateShortage
	switch {
	// 业务原因同样属于冲突，必须先保留可操作提示。
	case errors.As(err, &shortage), errors.Is(err, directory.ErrNameRecheck), errors.Is(err, directory.ErrEntryOwnerLapsed):
		return personnelFailure(err)
	case errors.As(err, &conflict):
		return personnelFailure(conflict)
	case errors.Is(err, directory.ErrInvalid):
		err = roles.ErrInvalid
	case errors.Is(err, directory.ErrForbidden):
		err = roles.ErrForbidden
	case errors.Is(err, directory.ErrConflict):
		err = roles.ErrConflict
	}
	return personnelFailure(err)
}

// PersonnelRules 查询人事固定审批规则。
func (s *Platform) PersonnelRules(ctx context.Context, in *api.Empty) (*api.WorkRules, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.WorkRules, error) {
		return w.PersonnelRules(ctx, in)
	})
}

// PublishPersonnelRule 发布当前账套的固定审批规则。
func (s *Platform) PublishPersonnelRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FixedRule, error) {
		return w.PublishPersonnelRule(ctx, in)
	})
}

// PreviewPersonnelApproval 本次校验不落受理。
func (s *Platform) PreviewPersonnelApproval(ctx context.Context, in *api.PersonnelApprovalAction) (*api.PersonnelApprovalReceipt, error) {
	ctx = directory.WithEntryStop(ctx, decideEntryStop)
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) {
		checkEntryMaterials(&w, in)
		return w.Approval(ctx, in, false)
	})
}

// ChangePersonnelApproval 按预览依据确认动作。
func (s *Platform) ChangePersonnelApproval(ctx context.Context, in *api.PersonnelApprovalAction) (*api.PersonnelApprovalReceipt, error) {
	ctx = directory.WithEntryStop(ctx, decideEntryStop)
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) {
		checkEntryMaterials(&w, in)
		return w.Approval(ctx, in, true)
	})
}

// PersonnelApprovalDesk 按最新权限回读我的待办。
func (s *Platform) PersonnelApprovalDesk(ctx context.Context, in *api.DeskQuery) (*api.WorkDesk, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.WorkDesk, error) {
		return w.PersonnelApprovalDesk(ctx, in)
	})
}
