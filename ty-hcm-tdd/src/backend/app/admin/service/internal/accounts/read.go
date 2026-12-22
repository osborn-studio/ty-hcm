// 账号读操作通过同一事务再次核对成员、管理资格和账套。
package accounts

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// Row 仅包含目录允许管理员查看的字段。
type Row = accountdirectory.Row

// Filter 不接受指定企业或账套。
type Filter = accountdirectory.Filter

// session 为一次获权操作保留事务内的核验依据。
type session struct {
	ctx      context.Context       // 已复核的上下文
	actor    roles.Actor           // 已核身份
	tx       *ent.Tx               // 同一事务
	snapshot roles.AccountSnapshot // 锁后依据
}

// within 跨企业成员冲突及登录名判重须读取全局证据，仅在通过授权后进入受限查询。
func (s *Store) within(ctx context.Context, a roles.Actor, op roles.AccountOperation, fn func(session) error) error {
	op.Run = func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		return fn(session{ctx: viewer.NewSystemViewerContext(ctx), actor: a, tx: tx, snapshot: v})
	}
	return translate(s.access.WithAccounts(ctx, a, op))
}

// translate 将平台及仓储错误转为账号业务分类。
func translate(err error) error {
	switch {
	case errors.Is(err, accountdirectory.ErrInvalid), errors.Is(err, accountwrite.ErrInvalid):
		return ErrInvalid
	case errors.Is(err, roles.ErrNotFound), errors.Is(err, accountdirectory.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, roles.ErrConflict), errors.Is(err, accountwrite.ErrConflict):
		return ErrConflict
	case errors.Is(err, roles.ErrForbidden), errors.Is(err, accountwrite.ErrForbidden):
		return ErrForbidden
	default:
		return err
	}
}

// scope 只在授权后计算本次查询范围。
func (x session) scope() accountdirectory.Scope {
	return accountdirectory.Scope{TenantID: x.actor.TenantID, BookID: x.actor.BookID, At: x.snapshot.Now, Shared: x.actor.RequireShared}
}

// one 预览、确认、回查都必须能看到当前账号。
func (x session) one(id uint32) (Row, error) {
	return accountdirectory.One(x.ctx, x.tx.Client(), x.scope(), id)
}

// List 返回同一范围内的过滤总数及分页。
func (s *Store) List(ctx context.Context, a roles.Actor, f Filter) ([]Row, int64, error) {
	var rows []Row
	var total int64
	err := s.within(ctx, a, roles.AccountOperation{}, func(x session) error {
		var e error
		rows, total, e = accountdirectory.List(x.ctx, x.tx.Client(), x.scope(), f)
		return e
	})
	return rows, total, err
}

// Get 详情沿用列表的数据边界。
func (s *Store) Get(ctx context.Context, a roles.Actor, id uint32) (Row, error) {
	var row Row
	err := s.within(ctx, a, roles.AccountOperation{}, func(x session) error {
		var e error
		row, e = x.one(id)
		return e
	})
	return row, err
}

// People 通过授权复核后才能检索核准人员及计数。
func (s *Store) People(ctx context.Context, a roles.Actor, f PeopleFilter) ([]Person, int64, error) {
	if err := s.within(ctx, a, roles.AccountOperation{}, func(session) error { return nil }); err != nil {
		return nil, 0, err
	}
	ps, err := approved(a)
	if err != nil {
		return nil, 0, err
	}
	return peoplePage(ps, f)
}
