package roles

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// WithWork 普通经办人只锁当前企业和本人账号，业务权限由回调在事务内解析。
func (s *Store) WithWork(ctx context.Context, a Actor, op AccountOperation) error {
	if !a.SelectionEnabled || a.BookID < 1 || a.Choice == nil || !a.Choice.Current(a.BookID) || op.Run == nil {
		return ErrForbidden
	}
	ctx = viewer.WithMember(ctx, a.UserID, a.TenantID)
	return s.inTx(ctx, func(tx *ent.Tx) error {
		if op.Write {
			if err := lockAccounts(ctx, tx, a, a.UserID); err != nil {
				return err
			}
		}
		return runWork(ctx, tx, a, op)
	})
}

// runWork 取得锁后读取当前时间和选账上下文。
func runWork(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) error {

	v, err := guard(ctx, tx, a.TenantID, op.Write)
	if err != nil {
		return err
	}
	now, err := readTime(ctx, tx, a.TenantID)
	if err != nil {
		return err
	}
	if err = op.Run(viewer.NewSystemViewerContext(ctx), tx, AccountSnapshot{Now: now, Guard: v}); err != nil {
		return err
	}
	if !a.Choice.Current(a.BookID) {
		return ErrForbidden
	}
	return nil

}
