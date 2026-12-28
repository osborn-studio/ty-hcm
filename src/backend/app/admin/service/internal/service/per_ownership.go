// 误开纠错复用人员登录、选账、请求正文和错误保护。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// HandleEntryOwnership 只从本次登录派生操作者和核权上下文。
func (s *Platform) HandleEntryOwnership(ctx context.Context, q *api.EntryOwnershipRequest) (*api.EntryOwnershipReply, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryOwnershipReply, error) {
		return w.EntryOwnership(ctx, q)
	})
}
