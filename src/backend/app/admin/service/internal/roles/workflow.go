package roles

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// WithWork 普通经办人只锁当前企业和本人账号，业务权限由回调在事务内解析。
func (s *Store) WithWork(ctx context.Context, a Actor, op AccountOperation) error {
	return s.TryLocked(ctx, a, op).BusinessError()
}

// TryLocked 与 WithWork 做同样的事，保留本次事务的真实结果，由调用方判断能否从头再来。
func (s *Store) TryLocked(ctx context.Context, a Actor, op AccountOperation) WorkAttempt {
	if !validWork(a, op) {
		return WorkAttempt{Err: ErrForbidden}
	}
	ctx = viewer.WithMember(ctx, a.UserID, a.TenantID)
	return AttemptTransaction(ctx, s.client, func(tx *ent.Tx) error {
		return lockedWork(ctx, tx, a, op)
	})
}

// ReadWork 在调用方已开好的只读快照里核对同样的账套和账号，不另开事务，也不接受写入。
func ReadWork(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) error {
	if tx == nil || op.Write || !validWork(a, op) {
		return ErrForbidden
	}
	return lockedWork(viewer.WithMember(ctx, a.UserID, a.TenantID), tx, a, op)
}

// validWork 在获取平台锁之前排除无效选账及空回调。
func validWork(a Actor, op AccountOperation) bool {
	return a.SelectionEnabled && a.BookID > 0 && a.Choice != nil && a.Choice.Current(a.BookID) && op.Run != nil
}

// lockedWork 读写复用平台的账号和企业控制行，写入总是先锁账号。
func lockedWork(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) error {
	var v int64
	var err error
	if op.Write {
		v, err = LockPersonnel(ctx, tx, a, op)
	} else {
		v, err = guard(ctx, tx, a.TenantID, false)
	}
	// 获取控制行后才重新读取同一数据库时刻和选账上下文。
	if err != nil {
		return err
	}
	now, err := readTime(ctx, tx, a.TenantID)
	if err != nil {
		return err
	}
	err = op.Run(viewer.NewSystemViewerContext(ctx), tx, AccountSnapshot{Now: now, Guard: v})
	if err == nil && !a.Choice.Current(a.BookID) {
		return ErrForbidden
	}
	return err
}
