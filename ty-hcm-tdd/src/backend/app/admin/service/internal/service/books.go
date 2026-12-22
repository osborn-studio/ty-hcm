// 账套入口只处理当前凭据、协议和业务错误翻译。
package service

import (
	"context"
	"errors"
	"strconv"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/bookopening"
	"go-wind-admin/app/admin/service/internal/identity"
)

// BooksEnabled 仅允许显式启用企业服务的装配注册接口。
func (s *Platform) BooksEnabled() bool { return s.Workspace() && s.directory.Books != nil }

// ListBooks 登录账号只能获取自己的核准候选和开账选项。
func (s *Platform) ListBooks(ctx context.Context, _ *api.Empty) (*api.BookList, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, bookFailure(err)
	}
	out := &api.BookList{MustReselect: a.MustReselect}
	if a.ContextCurrent() {
		out.SelectedId = strconv.FormatInt(a.BookID, 10)
	}
	out.Items, err = s.directory.BookOptions(ctx, a)
	if err != nil {
		return nil, bookFailure(identity.ErrBookUnavailable)
	}
	out.Openings, err = s.directory.Books.Options(ctx, a)
	if err != nil {
		return nil, bookFailure(err)
	}
	return out, nil
}

// OpenBook 资格由独立开账批准提供，企业管理员身份本身不产生资格。
func (s *Platform) OpenBook(ctx context.Context, in *api.BookOpening) (*api.BookOption, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, bookFailure(err)
	}
	result, err := s.directory.Books.Open(ctx, a, in)
	if err != nil {
		return nil, bookFailure(err)
	}
	return result, nil
}

// SelectBook 只接受规范十进制编号，换账后重新签发当前登录的令牌对。
func (s *Platform) SelectBook(ctx context.Context, in *api.BookSelection) (*api.TokenReply, error) {
	id, err := strconv.ParseInt(in.GetBookId(), 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != in.BookId {
		return nil, bookFailure(bookopening.ErrInvalid)
	}
	t, err := s.auth.SelectBook(ctx, token(ctx), id)
	if err != nil {
		return nil, bookFailure(err)
	}
	return reply(t, nil)
}

// bookFailure 不向企业端输出受限的其他企业、人员、权限和来源信息。
func bookFailure(err error) error {
	switch {
	case errors.Is(err, identity.ErrBookForbidden), errors.Is(err, bookopening.ErrForbidden):
		return kerr.Forbidden("BOOK_FORBIDDEN", "当前账号没有该账套或开账权限，请刷新核准列表")
	case errors.Is(err, bookopening.ErrInvalid):
		return kerr.BadRequest("BOOK_INVALID", "请检查账套名称、编号及核准资料")
	case errors.Is(err, bookopening.ErrConflict):
		return kerr.Conflict("BOOK_CONFLICT", "账套编号、申请或核算范围冲突，请刷新后重试")
	case errors.Is(err, identity.ErrBookUnavailable):
		return kerr.ServiceUnavailable("BOOK_UNAVAILABLE", "账套资格暂时无法核验，请稍后再试")
	default:
		return failure(err)
	}
}
