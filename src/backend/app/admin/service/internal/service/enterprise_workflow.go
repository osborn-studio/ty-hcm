package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// workflow 从登录态构建处理人，上游不接收企业或处理人参数。
func (s *Platform) workflow(ctx context.Context, endpoint string) (directory.Workflow, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return directory.Workflow{}, workflowFailure(endpoint, err)
	}
	return s.workflowFor(a, endpoint, token(ctx)), nil
}

// workflowFor 已核过身份以后的装配，网页和 AI 只读接口共用。只读接口没有网页令牌，传空值。
func (s *Platform) workflowFor(a identity.Actor, endpoint, credential string) directory.Workflow {
	actor := roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Admin: a.Admin, Epoch: a.Epoch,
		BookID: a.BookID, Choice: a.Choice, SelectionEnabled: a.SelectionEnabled, RequireShared: true}
	editor := directory.UserEditor{Store: s.directory, Access: s.roles, Actor: actor, Token: credential}
	w := directory.Workflow{User: a, Editor: editor, Endpoint: endpoint, ApprovalViews: s.ApprovalViews}
	// 资料采用的密钥与原件共用同一企业目录，批准事务内只读。
	if s.Materials != nil {
		w.ProfileStore = s.Materials(int64(a.TenantID))
	}
	if w.ApprovalViews == nil && s.Materials != nil {
		w.ApprovalViews = directory.OriginalAccess{Workflow: w, Store: s.Materials(int64(a.TenantID))}
	}
	return w
}

// workflowFailure 人事审批沿用平台原因码，但由受控 HTTP 层统一记录异常。
func workflowFailure(endpoint string, err error) error {
	if endpoint == "PER" {
		return platformFailure(err, false)
	}
	return failure(err)
}

// WorkflowDesk 当前工作台。
func (s *Platform) WorkflowDesk(ctx context.Context, in *api.DeskQuery) (*api.WorkDesk, error) {
	w, err := s.workflow(ctx, "Desk")
	if err != nil {
		return nil, err
	}
	out, err := w.Desk(ctx, in)
	return out, editorError(err)
}

// WorkflowRules 规则与目标。
func (s *Platform) WorkflowRules(ctx context.Context, in *api.Empty) (*api.WorkRules, error) {
	w, err := s.workflow(ctx, "Rules")
	if err != nil {
		return nil, err
	}
	out, err := w.Rules(ctx, in)
	return out, editorError(err)
}

// WorkflowDetail 原单与修订。
func (s *Platform) WorkflowDetail(ctx context.Context, in *api.WorkQuery) (*api.WorkDetail, error) {
	w, err := s.workflow(ctx, "Detail")
	if err != nil {
		return nil, err
	}
	out, err := w.Detail(ctx, in)
	return out, editorError(err)
}

// WorkflowEvents 按对象回查。
func (s *Platform) WorkflowEvents(ctx context.Context, in *api.WorkQuery) (*api.WorkEvents, error) {
	w, err := s.workflow(ctx, "Events")
	if err != nil {
		return nil, err
	}
	out, err := w.Events(ctx, in)
	return out, editorError(err)
}

// WorkflowSaveRule 固定规则发布。
func (s *Platform) WorkflowSaveRule(ctx context.Context, in *api.RuleChange) (*api.FixedRule, error) {
	w, err := s.workflow(ctx, "SaveRule")
	if err != nil {
		return nil, err
	}
	out, err := w.SaveRule(ctx, in)
	return out, editorError(err)
}

// WorkflowChange 处理并记录原单。
func (s *Platform) WorkflowChange(ctx context.Context, in *api.WorkAction) (*api.WorkReceipt, error) {
	w, err := s.workflow(ctx, "Change")
	if err != nil {
		return nil, err
	}
	out, err := w.Change(ctx, in)
	return out, editorError(err)
}

// WorkflowPreview 版本与办理人核对。
func (s *Platform) WorkflowPreview(ctx context.Context, in *api.WorkAction) (*api.WorkPreview, error) {
	w, err := s.workflow(ctx, "Preview")
	if err != nil {
		return nil, err
	}
	out, err := w.Preview(ctx, in)
	return out, editorError(err)
}

// WorkflowFile 受限材料下载。
func (s *Platform) WorkflowFile(ctx context.Context, in *api.WorkQuery) (*api.WorkFile, error) {
	w, err := s.workflow(ctx, "File")
	if err != nil {
		return nil, err
	}
	out, err := w.File(ctx, in)
	return out, editorError(err)
}
