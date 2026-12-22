// 管理员变更仅通过已有管理员会话进入，受控恢复没有 HTTP 方法。
package service

import (
	"context"
	"errors"
	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/roles"
)

// adminError 区分接替空档与过期预览。
func adminError(err error) error {
	switch {
	case errors.Is(err, adminwrite.ErrGap):
		return kerr.Conflict("ADMIN_GAP", "接替人尚未生效或不能覆盖原管理时段")
	case errors.Is(err, roles.ErrConflict):
		return kerr.Conflict("ADMIN_CONFLICT", "管理范围、人员或预览已变化，请刷新后重试")
	case errors.Is(err, roles.ErrInvalid):
		return kerr.BadRequest("ADMIN_INVALID", "请核对管理对象、时段和办理原因")
	case errors.Is(err, roles.ErrForbidden):
		return kerr.Forbidden("ADMIN_FORBIDDEN", "请核对管理资格和双方身份，不能给本人增权")
	default:
		return failure(err)
	}
}

// GetAdminStatus 返回当前管理账套的覆盖情况。
func (s *Platform) GetAdminStatus(ctx context.Context, q *api.AdminQuery) (*api.AdminStatus, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, adminError(err)
	}
	out, err := s.authority.Read(ctx, a, q)
	return out, adminError(err)
}

// PreviewAdmin 在同一事务内按拟办理状态核对覆盖。
func (s *Platform) PreviewAdmin(ctx context.Context, q *api.AdminInput) (*api.AdminImpact, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, adminError(err)
	}
	out, err := s.authority.Preview(ctx, a, q)
	return out, adminError(err)
}

// ChangeAdmin 仅接受原预览凭证。
func (s *Platform) ChangeAdmin(ctx context.Context, q *api.AdminConfirm) (*api.AdminReceipt, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, adminError(err)
	}
	out, err := s.authority.Change(ctx, a, q)
	return out, adminError(err)
}
