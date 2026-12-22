// 真实隔离数据库上的账套查询取消必须走系统故障，恢复后重新取数。
package server_test

import (
	"context"
	"sync/atomic"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestORG01PersonalBookFailure 仅注入查询取消，仍执行项目原有读取和 HTTP 错误映射。
func TestORG01PersonalBookFailure(t *testing.T) {
	f := bookFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	selected := f.call(t, "books", nil, 200)["selectedId"]
	var interrupted atomic.Bool
	f.db.Client.HcmBook.Intercept(cancelOneBookRead(&interrupted))
	// 除了错误分类，还要检查未泄露原账套正文。
	result := f.call(t, allocationMine, nil, 503)
	if !interrupted.Load() || result["reason"] != "PLAT_UNAVAILABLE" || result["context"] != nil || result["items"] != nil {
		t.Fatal("账套读取异常未明确拒绝本次返回")
	}
	checkBookRead(t, f, selected, "Asia/Shanghai")
}

// cancelOneBookRead 只取消一次真实查询，后续请求使用其自己的正常上下文。
func cancelOneBookRead(interrupted *atomic.Bool) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			// 不改动查询返回值或错误。
			if interrupted.CompareAndSwap(false, true) {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			return next.Query(ctx, q)
		})
	})
}
