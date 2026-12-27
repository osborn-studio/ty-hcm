// 授权来源的另一名核准人必须仍拥有原账套管理权，原申请账号换绑后不能再复核。
package roles

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"time"
)

// ReviewManager 由已经持有企业及授权账套锁的补件事务复验发起人的原身份。
func ReviewManager(ctx context.Context, tx *ent.Tx, a Actor, at time.Time) error {
	if !a.Admin || a.BookID <= 0 || a.Epoch <= 0 {
		return ErrForbidden
	}
	if _, err := requestEpoch(ctx, tx, a); err != nil {
		return err
	}
	return verifyMembership(ctx, tx.Client(), a, at)
}
