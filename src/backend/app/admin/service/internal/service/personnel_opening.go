// 名单核对按当前选账和独立的办理资格执行。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// openingCall 仅从当前会话的企业取受控资料仓储。
func (s *Platform) openingCall(ctx context.Context, in *api.OpeningRequest, step string) (*api.OpeningReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.OpeningReply, error) {
		if s.Materials == nil {
			return nil, roles.ErrForbidden
		}
		return a.Opening(ctx, in, s.Materials(int64(a.User.TenantID)), step)
	})
}

// PreviewOpening 校验原件与正式版本。
func (s *Platform) PreviewOpening(ctx context.Context, in *api.OpeningRequest) (*api.OpeningReply, error) {
	return s.openingCall(ctx, in, "preview")
}

// SubmitOpening 冻结独立核对的修订。
func (s *Platform) SubmitOpening(ctx context.Context, in *api.OpeningRequest) (*api.OpeningReply, error) {
	return s.openingCall(ctx, in, "submit")
}

// ReviewOpening 当前核对者在原事务内决定。
func (s *Platform) ReviewOpening(ctx context.Context, in *api.OpeningRequest) (*api.OpeningReply, error) {
	return s.openingCall(ctx, in, "review")
}
