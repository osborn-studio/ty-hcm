// Holo 组织管理入口沿用平台认证，按资源授权。
package service

import (
	"context"
	"errors"
	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"log"
	"runtime/debug"
	"strings"
)

// DirectoryHTTP 与旧平台服务并列，避免覆盖同名角色接口。
type DirectoryHTTP struct {
	Store *directory.Store // 共享授权和写入存储
}

// Directory 返回独立通用验收实例使用的适配器。
func (s *Platform) Directory() *DirectoryHTTP {
	if s.directory == nil || !s.directory.Enabled {
		return nil
	}
	return &DirectoryHTTP{Store: s.directory}
}

// dirFailure 只记录异常类型和服务堆栈，避免泄露成员身份和凭据。
func dirFailure(err error) error {
	if err == nil {
		return nil
	}
	log.Printf("DIRECTORY_FAILURE %T\n%s", err, debug.Stack())
	return directoryStatus(err)
}

// directoryStatus 区分资料占用、普通冲突和访问拒绝。
func directoryStatus(err error) error {
	switch {
	case errors.Is(err, directory.ErrInvalid), ent.IsValidationError(err):
		return kerr.BadRequest("INVALID_DIRECTORY", "请核对必填项、字段格式及所选范围")
	case errors.Is(err, roles.ErrPresets):
		return failure(err)
	case errors.Is(err, directory.ErrPersonnelInUse):
		return personnelImpactFailure(err)
		// 通用目录冲突保留原原因码。
	case errors.Is(err, directory.ErrConflict), ent.IsConstraintError(err):
		return kerr.Conflict("DIRECTORY_CONFLICT", "名称、编码重复或记录已变更，请刷新后重试")
	case errors.Is(err, directory.ErrInUse):
		return kerr.Conflict("DIRECTORY_IN_USE", "仍有在用的下级、岗位或成员关联，请先处理引用")
	case errors.Is(err, directory.ErrNotFound), ent.IsNotFound(err):
		return kerr.NotFound("DIRECTORY_NOT_FOUND", "对象不存在或已不可见")
	case errors.Is(err, directory.ErrForbidden):
		return kerr.Forbidden("DIRECTORY_FORBIDDEN", "无权执行此操作")
	case errors.Is(err, identity.ErrUnauthenticated):
		return failure(err)
	default:
		return kerr.ServiceUnavailable("DIRECTORY_UNAVAILABLE", "目录服务暂不可用，请稍后重试")
	}
}

// ListOrgUnits 查询组织。
func (s *DirectoryHTTP) ListOrgUnits(ctx context.Context, in *api.DirectoryQuery) (*api.DirectoryList, error) {
	log.Print("【通用管理-查询组织】请求=已收到")
	out, err := s.Store.List(ctx, token(ctx), "org", in)
	return out, dirFailure(err)
}

// CreateOrgUnit 新增组织。
func (s *DirectoryHTTP) CreateOrgUnit(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-新增组织】请求=已收到")
	if in.Id != 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "org", in)
	return out, dirFailure(err)
}

// UpdateOrgUnit 更新组织。
func (s *DirectoryHTTP) UpdateOrgUnit(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-更新组织】请求=已收到")
	if in.Id == 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "org", in)
	return out, dirFailure(err)
}

// ListPositions 查询岗位。
func (s *DirectoryHTTP) ListPositions(ctx context.Context, in *api.DirectoryQuery) (*api.DirectoryList, error) {
	log.Print("【通用管理-查询岗位】请求=已收到")
	out, err := s.Store.List(ctx, token(ctx), "position", in)
	return out, dirFailure(err)
}

// CreatePosition 新增岗位。
func (s *DirectoryHTTP) CreatePosition(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-新增岗位】请求=已收到")
	if in.Id != 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "position", in)
	return out, dirFailure(err)
}

// UpdatePosition 更新岗位。
func (s *DirectoryHTTP) UpdatePosition(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-更新岗位】请求=已收到")
	if in.Id == 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "position", in)
	return out, dirFailure(err)
}

// ListUsers 查询用户。
func (s *DirectoryHTTP) ListUsers(ctx context.Context, in *api.DirectoryQuery) (*api.DirectoryList, error) {
	log.Print("【通用管理-查询用户】请求=已收到")
	out, err := s.Store.List(ctx, token(ctx), "user", in)
	return out, dirFailure(err)
}

// CreateUser 新增用户。
func (s *DirectoryHTTP) CreateUser(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-新增用户】请求=已收到")
	if in.Id != 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "user", in)
	return out, dirFailure(err)
}

// UpdateUser 更新用户。
func (s *DirectoryHTTP) UpdateUser(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-更新用户】请求=已收到")
	if in.Id == 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "user", in)
	return out, dirFailure(err)
}

// ListRoles 查询角色。
func (s *DirectoryHTTP) ListRoles(ctx context.Context, in *api.DirectoryQuery) (*api.DirectoryList, error) {
	log.Print("【通用管理-查询角色】请求=已收到")
	out, err := s.Store.List(ctx, token(ctx), "role", in)
	return out, dirFailure(err)
}

// CreateRole 新增角色。
func (s *DirectoryHTTP) CreateRole(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-新增角色】请求=已收到")
	if in.Id != 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "role", in)
	return out, dirFailure(err)
}

// UpdateRole 更新角色。
func (s *DirectoryHTTP) UpdateRole(ctx context.Context, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	log.Print("【通用管理-更新角色】请求=已收到")
	if in.Id == 0 {
		return nil, dirFailure(directory.ErrInvalid)
	}
	out, err := s.Store.Change(ctx, token(ctx), "role", in)
	return out, dirFailure(err)
}

// ListPermissions 查询权限。
func (s *DirectoryHTTP) ListPermissions(ctx context.Context, in *api.DirectoryQuery) (*api.DirectoryList, error) {
	log.Print("【通用管理-查询权限】请求=已收到")
	out, err := s.Store.List(ctx, token(ctx), "permission", in)
	return out, dirFailure(err)
}

// personnelImpactFailure 只展示目录授权范围内服务端构造的业务说明。
func personnelImpactFailure(err error) error {
	message := "本组织仍有人事单据需要核实，请先检查入职、异动和离职办理情况"
	var detail *directory.PersonnelImpactError
	if errors.As(err, &detail) {
		message += "。" + strings.Join(detail.Notes, "。")
	}
	return kerr.Conflict("DIRECTORY_PERSONNEL_IN_USE", message)
}
