// 企业级用户表单复用 Wire 注入的目录、角色与会话。
package service

import (
	"context"
	"errors"
	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// userEditor 根据当前会话和服务配置创建本次受理上下文。
func (s *Platform) userEditor(ctx context.Context) (directory.UserEditor, error) {
	a, err := s.enterpriseActor(ctx)
	if err != nil {
		return directory.UserEditor{}, failure(err)
	}
	return directory.UserEditor{Store: s.directory, Access: s.roles, Actor: a, Token: token(ctx)}, nil
}

// editorError 按失败业务提示用户，不传输内部权限证据。
func editorError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, adminwrite.ErrGap):
		return adminError(err)
	// 缺核准件与内容过期分开，页面据此保留已填内容。内部凭据和来源文件不得进入响应。
	case errors.Is(err, grantbasis.ErrSource):
		return kerr.Conflict("GRANT_UNAPPROVED", grantbasis.ErrSource.Error())
	case errors.Is(err, roles.ErrConflict), errors.Is(err, directory.ErrConflict):
		return kerr.Conflict("USER_EDITOR_CHANGED", "申请、身份、授权或预览已变化，请重新核对后确认")
	case errors.Is(err, directory.ErrInvalid), errors.Is(err, directory.ErrForbidden), errors.Is(err, directory.ErrNotFound), errors.Is(err, directory.ErrInUse):
		return dirFailure(err)
	case errors.Is(err, roles.ErrInvalid):
		return kerr.BadRequest("USER_EDITOR_INVALID", "请核对变更对象、角色范围和有效期限")
	default:
		return accountError(err)
	}
}

// ReadEditor 读取当前可办理的身份、历史和职责。
func (s *Platform) ReadEditor(ctx context.Context, q *api.EditorQuery) (*api.UserEditor, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := u.Read(ctx, q.GetUserId())
	return out, editorError(err)
}

// PreviewEditor 锁内预演后回滚，不发放可单独确认的身份或分配票据。
func (s *Platform) PreviewEditor(ctx context.Context, in *api.UserEdit) (*api.UserEditImpact, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	out, _, err := u.Edit(ctx, in, false)
	return out, editorError(err)
}

// ApplyEditor 只返回同一用户的目录回执，客户端按新权限重读。
func (s *Platform) ApplyEditor(ctx context.Context, in *api.UserEdit) (*identity.DirectoryReceipt, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	_, out, err := u.Edit(ctx, in, true)
	return out, editorError(err)
}
