// 在隔离 PostgreSQL 中让另一事务在发现绑定后、锁账号前完成换绑。
package roles

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010BindingMoved 相同自然人换绑也须先回滚本次事务，重新从账号锁开始。
func TestPER0010BindingMoved(t *testing.T) {
	s, a := postgresStore(t)
	a.Choice, a.SelectionEnabled = bookChoice(a.BookID), true
	changed := movePER0010Binding(t, s.client, a)
	var calls atomic.Int32
	op := AccountOperation{Write: true, Run: func(context.Context, *ent.Tx, AccountSnapshot) error {
		calls.Add(1)
		return nil
	}}
	// 漏掉新绑定的事务不能继续执行业务回调。
	first := s.TryWork(t.Context(), a, op)
	if !changed.Load() || !first.RolledBack || first.Err == nil || calls.Load() != 0 {
		t.Fatal("换绑后沿用旧锁集合")
	}
	// 重取的新事务重新锁定新绑定。
	if next := s.TryWork(t.Context(), a, op); next.Err != nil || calls.Load() != 1 {
		t.Fatal("重取后仍未锁定新绑定")
	}
}

// movePER0010Binding 仅在第一次取得账号锁之前，用另一连接提交一条合法的替换绑定。
func movePER0010Binding(t *testing.T, db *ent.Client, a Actor) *atomic.Bool {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	user := int64(a.UserID)
	if !db.HcmPersonBinding.Query().Where(b.UserID(user), b.EndedAtIsNil()).ExistX(ctx) {
		db.HcmPersonBinding.Create().SetUserID(user).SetPersonKey("synthetic").SetEvidenceRef("approved").SetBoundAt(time.Now().UTC().Add(-time.Hour)).ExecX(ctx)
	}
	var changed atomic.Bool
	db.HcmAccountEpoch.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			// 真实写在独立事务中提交。
			if !changed.Swap(true) {
				replacePER0010Binding(ctx, db, user)
			}
			return next.Query(c, q)
		})
	}))
	return &changed
}

// replacePER0010Binding 同一时点结束旧关联并建新关联。
func replacePER0010Binding(ctx context.Context, db *ent.Client, user int64) {
	tx, err := db.Tx(ctx)
	// 测试连接建立失败立即报告。
	if err != nil {
		panic(err)
	}
	old := tx.HcmPersonBinding.Query().Where(b.UserID(user), b.EndedAtIsNil()).OnlyX(ctx)
	now := time.Now().UTC()
	tx.HcmPersonBinding.UpdateOne(old).SetEndedAt(now).AddVersion(1).ExecX(ctx)
	tx.HcmPersonBinding.Create().SetUserID(user).SetPersonKey(old.PersonKey).SetEvidenceRef(old.EvidenceRef).SetBoundAt(now).ExecX(ctx)
	// 测试事务不可静默失败。
	if err := tx.Commit(); err != nil {
		panic(err)
	}
}
