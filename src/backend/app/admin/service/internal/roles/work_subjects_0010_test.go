// 用真实事务复核跨账号依赖发生变化时的回滚和重新取键。
package roles

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010RelatedChanged 取企业锁后发现遗漏账号，不得逆序补锁或执行写回调。
func TestPER0010RelatedChanged(t *testing.T) {
	s, a := postgresStore(t)
	a.Choice, a.SelectionEnabled = bookChoice(a.BookID), true
	ctx := viewer.NewSystemViewerContext(t.Context())
	user := int64(a.UserID)
	if !s.client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(user), hcmpersonbinding.EndedAtIsNil()).ExistX(ctx) {
		s.client.HcmPersonBinding.Create().SetUserID(user).SetPersonKey("synthetic").SetEvidenceRef("approved").SetBoundAt(time.Now().UTC()).ExecX(ctx)
	}
	// 当前人不变，第一次读依赖时未发现的另一账号必须触发整笔回滚。
	reads, writes := 0, 0
	op := AccountOperation{Write: true, Run: func(context.Context, *ent.Tx, AccountSnapshot) error { writes++; return nil }}
	op.Related = func(context.Context, *ent.Tx) ([]uint32, error) {
		reads++
		if reads == 1 {
			return nil, nil
		}
		return []uint32{a.UserID + 1}, nil
	}
	attempt := s.TryWork(ctx, a, op)
	if !attempt.RolledBack || !errors.Is(attempt.Err, ErrWorkSetChanged) || writes != 0 || reads != 2 {
		t.Fatalf("依赖已变仍调用业务回调 %+v %d %d", attempt, reads, writes)
	}
}
