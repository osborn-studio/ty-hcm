package roles

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"time"
)

// ReviewDirect 直授核准仅能在相同登录、账套、操作和预览条件下使用。
func (s *Store) ReviewDirect(a Actor, digest string, write bool) error {
	return s.reviewShared(a, "DIRECT", digest, write)
}

// WithSubject 本人访问先取企业共享锁，实际访问还需在回调内复核当前登录与选账。
func (s *Store) WithSubject(ctx context.Context, a Actor, run func(context.Context, *ent.Tx, time.Time) error) error {
	if a.BookID < 1 || a.Choice == nil || !a.Choice.Current(a.BookID) || run == nil {
		return ErrForbidden
	}
	ctx = viewer.WithMember(ctx, a.UserID, a.TenantID)
	return s.inTx(ctx, func(tx *ent.Tx) error {
		if _, err := guard(ctx, tx, a.TenantID, false); err != nil {
			return err
		}
		now, err := readTime(ctx, tx, a.TenantID)
		if err != nil {
			return err
		}
		if err = run(viewer.NewSystemViewerContext(ctx), tx, now); err != nil {
			return err
		}
		if !a.Choice.Current(a.BookID) {
			return ErrForbidden
		}
		return nil
	})
}
