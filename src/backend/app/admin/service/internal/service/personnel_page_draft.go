// 页面草稿沿用统一选账、日志、严格正文和资料仓储。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// SavePersonnelPageRevision 保存当前异动或离职修订，送审仍走审批预览和确认。
func (s *Platform) SavePersonnelPageRevision(ctx context.Context, q *api.PageRevisionRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) {
		return w.PageRevision(ctx, q, "SAVE")
	})
}

// VoidPersonnelPageRevision 只作废尚未送审的当前修订。
func (s *Platform) VoidPersonnelPageRevision(ctx context.Context, q *api.PageRevisionRequest) (*api.PersonnelApprovalReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.PersonnelApprovalReceipt, error) {
		return w.PageRevision(ctx, q, "VOID")
	})
}

// CreateEntryPageDraft 新建待发起原单。
func (s *Platform) CreateEntryPageDraft(ctx context.Context, q *api.EntryPageDraftRequest) (*api.EntryPageDraftReply, error) {
	return s.pageDraft(ctx, q, "CREATE")
}

// SaveEntryPageDraft 按页面版本替换待发起内容。
func (s *Platform) SaveEntryPageDraft(ctx context.Context, q *api.EntryPageDraftRequest) (*api.EntryPageDraftReply, error) {
	return s.pageDraft(ctx, q, "SAVE")
}

// ReadEntryPageDraft 回读最新授权版本。
func (s *Platform) ReadEntryPageDraft(ctx context.Context, q *api.EntryPageDraftRequest) (*api.EntryPageDraftReply, error) {
	return s.pageDraft(ctx, q, "READ")
}

// pageDraft 资料密钥来自当前企业，读取也重新验权。
func (s *Platform) pageDraft(ctx context.Context, q *api.EntryPageDraftRequest, action string) (*api.EntryPageDraftReply, error) {
	return rosterCall(ctx, s, q, func(a directory.SelfAccess) (*api.EntryPageDraftReply, error) {
		store, err := (SelfPortImpl{Materials: s.Materials}).store(int64(a.User.TenantID))
		if err != nil {
			return nil, err
		}
		return a.EntryPageDraft(ctx, q, action, store)
	})
}
