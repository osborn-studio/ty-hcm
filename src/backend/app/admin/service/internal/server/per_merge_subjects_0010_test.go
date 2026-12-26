// 合并前必须提前锁定原自然人的相关绑定，不得锁人员后逆序补锁账号。
package server_test

import (
	"context"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010MergeSubjects 审批及合并原单涉及的旧账号，必须先于人员与标识加锁。
func TestPER0010MergeSubjects(t *testing.T) {
	a, pair := mergePair(t)
	_, user := a.bindOrigin(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var ok, miss atomic.Int32
	db.HcmPerIdentifier.Intercept(mergeAccounts0010(ctx, db, user, [2]*atomic.Int32{&ok, &miss}))
	a.resolveApply(t, a.resolutionSource(t, "MERGE", pair))
	if miss.Load() != 0 || ok.Load() < 2 {
		t.Fatalf("合并取标识前账号未锁 %d 次，已锁 %d 次", miss.Load(), ok.Load())
	}
}

// mergeAccounts0010 只观察企业排他锁，不将预览的共享读误作写入。
func mergeAccounts0010(ctx context.Context, db *ent.Client, user int64, counts [2]*atomic.Int32) ent.Interceptor {
	ok, miss := counts[0], counts[1]
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			// 同时验证企业行和被清退账号，不以只锁办理人代替。
			skip := sql.WithLockAction(sql.SkipLocked)
			if len(db.HcmTenantGuard.Query().ForShare(skip).AllX(ctx)) == 0 {
				if len(db.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(user)).ForUpdate(skip).AllX(ctx)) != 0 {
					miss.Add(1)
				} else {
					ok.Add(1)
				}
			}
			return next.Query(c, q)
		})
	})
}
