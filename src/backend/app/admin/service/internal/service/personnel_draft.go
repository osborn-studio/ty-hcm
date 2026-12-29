// 人工入职由固定路由确定动作，客户端不得提交操作者和身份范围。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CreatePersonnelDraft 只接受当前选账身份的新建操作。
func (s *Platform) CreatePersonnelDraft(ctx context.Context, in *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	return s.personnelDraft(ctx, in, "CREATE")
}

// SavePersonnelDraft 只接受当前选账身份的暂存操作。
func (s *Platform) SavePersonnelDraft(ctx context.Context, in *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	return s.personnelDraft(ctx, in, "SAVE")
}

// ReadPersonnelDraft 只接受当前选账身份的读取操作。
func (s *Platform) ReadPersonnelDraft(ctx context.Context, in *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	return s.personnelDraft(ctx, in, "READ")
}

// PreviewPersonnelDraft 只接受当前选账身份的预览操作。
func (s *Platform) PreviewPersonnelDraft(ctx context.Context, in *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	return s.personnelDraft(ctx, in, "PREVIEW")
}

// VoidPersonnelDraft 只接受当前选账身份的作废操作。
func (s *Platform) VoidPersonnelDraft(ctx context.Context, in *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	return s.personnelDraft(ctx, in, "VOID")
}

// personnelDraft 限流及认证优先于来源读取。
func (s *Platform) personnelDraft(ctx context.Context, in *api.PersonnelDraftRequest, action string) (result *api.PersonnelDraftReply, failure error) {
	defer protectDraft(&result, &failure)
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	// 拒绝从查询串或未声明字段注入身份与来源。
	if !draftBody(ctx, in) || !validDraftInput(in, action) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	access := directory.SelfAccess{Store: s.roles, User: a}
	// 待发起稿没有旧人工来源，按同一作废动作校验登记号。
	if action == "VOID" && in.Origin == "PAGE" {
		return draftResult(access.VoidPageDraft(ctx, in))
	}
	if s.legacyDisabled && action != "READ" && action != "VOID" {
		return nil, disabledAfter(access.LegacyDraftAccess(ctx, in, action))
	}
	return draftResult(access.Draft(ctx, action, in))
}

// draftResult 对外统一业务原因和跟踪号。
func draftResult[T any](out *T, err error) (*T, error) {
	if err != nil {
		return nil, personnelFailure(err)
	}
	return out, nil
}
