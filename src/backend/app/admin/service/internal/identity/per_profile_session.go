// 本人资料的会话入口：范围只来自当前令牌，没有绑定不算错误，由读取方回答没有关联。
package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// ProfileScope 本人资料的读取范围，全部由会话核出，调用方不能指定人员、工号或公司。
type ProfileScope struct {
	Tenant    uint32    // 当前企业
	Binding   int64     // 本人绑定编号，没有绑定或没有有效成员时为零
	Dedicated bool      // 入职专用会话，只供本次读取判断，不改变会话用途
	At        time.Time // 本次读取的统一时刻
}

// profileRead 在同一只读快照内读取本人资料。
type profileRead[T any] func(context.Context, *ent.Client, ProfileScope) (T, error)

// WithProfileSession 读取前后都检查令牌，途中退出或轮换时不返回任何内容。
func WithProfileSession[T any](ctx context.Context, m *Manager, token string, read profileRead[T]) (T, error) {
	var zero T
	k := sha256.Sum256([]byte(token))
	s := m.lookup(k)
	if s == nil || s.access != k || !m.now().Before(s.expires) {
		return zero, ErrUnauthenticated
	}
	// 系统查询只服务于本会话已绑定的人员，不交给调用方扩大范围。
	out, err := profileSnapshot(viewer.NewSystemViewerContext(ctx), m, s, read)
	if m.lookup(k) != s || !m.now().Before(s.expires) {
		return zero, ErrUnauthenticated
	}
	if err != nil {
		return zero, err
	}
	return out, nil
}

// profileSnapshot 账号、成员、凭据、绑定和代次与资料在同一只读快照里核对。
func profileSnapshot[T any](ctx context.Context, m *Manager, s *session, read profileRead[T]) (T, error) {
	var zero T
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return zero, queryError(err)
	}
	defer cleanup.Finish(tx.Rollback)
	at := m.now()
	view := &Manager{db: tx.Client(), now: func() time.Time { return at }}
	a, err := view.verified(ctx, s)
	if err != nil {
		return zero, err
	}
	// 成员关系失效后绑定不再有效，按没有关联处理。
	scope := ProfileScope{Tenant: a.TenantID, Dedicated: a.entryOnly, At: at}
	if a.MembershipID != 0 {
		scope.Binding = s.binding
	}
	return read(ctx, tx.Client(), scope)
}
