// 真实用户从旧入口创建异动，授权拒绝必须发生在任何来源查键前。
package server_test

import (
	"context"
	"sync/atomic"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0018BeforeSource 原绑定有效但没有五种办理权时，也不得预读锁定来源。
func TestPER0018BeforeSource(t *testing.T) {
	a := legacyFixture18(t)
	var queries atomic.Int32
	a.db.Client.HcmPerPolicy.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			queries.Add(1)
			return next.Query(ctx, q)
		})
	}))
	// 同一申请无论来源存在与否均不得泄露，也不得提前解析目标雇佣。
	for path, q := range legacyChanges18() {
		t.Run(path, func(t *testing.T) {
			got := a.checker.call(t, "enterprise-personnel/"+path, q, 403)
			if got["reason"] != "PER_FORBIDDEN" || queries.Swap(0) != 0 {
				t.Fatal("无业务权限仍读取受控来源")
			}
		})
	}
}
