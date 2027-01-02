// 数据范围配置由统一管理入口验权，本人查询只使用当前登录态。
package service

import (
	"context"
	"errors"
	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// scopeError 区分可转授权、单个配置缺失和配置已变化。
func scopeError(err error) error {
	switch {
	case errors.Is(err, roles.ErrForbidden):
		return kerr.Forbidden("SCOPE_FORBIDDEN", "请核对转授权资格、人员绑定和同人限制")
	case errors.Is(err, roles.ErrInvalid):
		return kerr.BadRequest("SCOPE_INVALID", "请核对角色上限、成员范围、期限和原因")
	// 申请已经存下但没有生效，不能按成功返回，也不能让经办人误以为申请丢失。
	case errors.Is(err, grantbasis.ErrHeld):
		return kerr.Conflict("GRANT_HELD", grantbasis.ErrHeld.Error())
	case errors.Is(err, grantbasis.ErrSource):
		return kerr.Conflict("SCOPE_CONFLICT", grantbasis.ErrSource.Error())
	case errors.Is(err, roles.ErrConflict):
		return kerr.Conflict("SCOPE_CONFLICT", "授权配置或预览已变化，请重新读取后预览")
	case errors.Is(err, roles.ErrNotFound):
		return kerr.NotFound("SCOPE_NOT_FOUND", "该角色或成员当前不可配置")
	default:
		return failure(err)
	}
}

// GetAllocation 账号为空时按角色读取上限。
func (s *Platform) GetAllocation(ctx context.Context, q *api.AllocationQuery) (*api.AllocationView, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	out, err := s.allocations.Read(ctx, a, q)
	// 多账套新成员还没有本账套的开户或分配依据。只允许已通过全企业复验的管理人
	// 按用户编辑同一口径回读，仍仅返回所选账套。分支经办人保持原不可见结果。
	if errors.Is(err, roles.ErrNotFound) && s.BooksEnabled() && q.GetUserId() != 0 {
		a.RequireShared = true
		out, err = s.allocations.Read(ctx, a, q)
		if errors.Is(err, roles.ErrForbidden) {
			return nil, scopeError(roles.ErrNotFound)
		}
	}
	return out, scopeError(err)
}

// PreviewAllocation 只冻结申请，不落业务数据。
func (s *Platform) PreviewAllocation(ctx context.Context, in *api.AllocationInput) (*api.AllocationImpact, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	// 共用模板只能通过企业级整批预览。成员范围仍由当前账套办理。
	if s.BooksEnabled() && in.GetAction() == "LIMIT" {
		return nil, moved()
	}
	out, err := s.allocations.Preview(ctx, a, in)
	return out, scopeError(err)
}

// ChangeAllocation 重新验证当前身份和原始票据。
func (s *Platform) ChangeAllocation(ctx context.Context, c *api.AllocationConfirm) (*api.AllocationReceipt, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	// 旧的上限票据不能覆盖整批角色修订。
	if s.BooksEnabled() && c.GetAction() == "LIMIT" {
		return nil, moved()
	}
	out, err := s.allocations.Change(ctx, a, c)
	return out, scopeError(err)
}

// MyScopes 不可查询其他人员。
func (s *Platform) MyScopes(ctx context.Context, _ *api.Empty) (*api.PersonalScopes, error) {
	snapshot, err := s.auth.Personal(ctx, token(ctx))
	// 认证、撤权和依赖失败仍走统一错误映射。
	if err != nil {
		return nil, scopeError(err)
	}
	return s.allocations.Mine(snapshot), nil
}
