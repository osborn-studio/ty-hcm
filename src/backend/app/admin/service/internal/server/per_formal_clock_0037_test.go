// 正式入职的验收目录和业务日期仅作用于本用例创建的隔离客户端。
package server_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0037FormalDates 按账套当地日推进，不改锁版本、系统时钟或其他企业。
func TestPER0037FormalDates(t *testing.T) {
	db := startDB(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	clock := formalClock0037{zone: zone}
	db.Client.HcmTenantGuard.Intercept(ent.InterceptFunc(clock.shift0037))
	// 比较同一笔真实锁内的 PostgreSQL 时刻。
	// 测试上下文在清理前取消，事务只由下面的回滚断言收尾。
	tx, err := db.Client.Tx(context.WithoutCancel(ctx))
	ensure(t, err)
	t.Cleanup(func() { ensure(t, tx.Rollback()) })
	const tenant = 40077
	tx.HcmTenantGuard.Create().SetID(tenant).SaveX(ctx)
	// 新建控制行由本事务持锁，时钟必须保留来自数据库的非零时刻。
	first, err := roles.CurrentTime(ctx, tx, tenant)
	ensure(t, err)
	tomorrow := first.In(zone).AddDate(0, 0, 1).Format(time.DateOnly)
	clock.choose0037(t, tomorrow)
	next, err := roles.CurrentTime(ctx, tx, tenant)
	ensure(t, err)
	if next.In(zone).Format(time.DateOnly) != tomorrow {
		t.Fatal("未按账套日推进")
	}
}

// formalOptions0037 扩展动作仍须另经真实授权。入职日和业务日不传时均用账套当日。
type formalOptions0037 struct {
	Extend func([]object) []object // 在原目录追加动作
	Entry  string                  // 申请人的实际到岗日
	Today  string                  // 锁内办理日
	Limit  *int64                  // 核准岗位编制上限，空值沿用四人
}

// formalClock0037 只偏移测试占用的企业时刻，仍保留数据库每次加锁后的实际时差。
type formalClock0037 struct {
	zone   *time.Location // 当前账套时区
	offset atomic.Int64   // 相对数据库时刻的纳秒偏移
}

// shift0037 在真实查询返回后仅给锁内时间加偏移。禁止替换企业行、版本、权限或业务事实。
func (c *formalClock0037) shift0037(next ent.Querier) ent.Querier {
	return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
		v, err := next.Query(ctx, q)
		rows, ok := v.([]struct {
			Version int64     // 实际控制行
			Stamp   time.Time // 数据库时钟
		})
		if err == nil && ok && len(rows) == 1 && !rows[0].Stamp.IsZero() {
			// 数据库时刻只到微秒。Linux 的进程时钟带纳秒，不截掉就会和存回来的时刻对不上。
			rows[0].Stamp = rows[0].Stamp.Add(time.Duration(c.offset.Load())).Truncate(time.Microsecond)
		}
		return v, err
	})
}

// choose0037 账套日必须是合法日历日，不向系统或别的连接写入时区。
func (c *formalClock0037) choose0037(t *testing.T, day string) {
	t.Helper()
	now := time.Now().In(c.zone)
	if day == "" || day == now.Format(time.DateOnly) {
		c.offset.Store(0)
		return
	}
	value, err := time.ParseInLocation(time.DateOnly, day, c.zone)
	ensure(t, err)
	c.offset.Store(int64(value.Add(12 * time.Hour).Sub(now)))
}

// today0037 当前账套办理日，与发单约定的到岗日分开。
func (c *formalClock0037) today0037() string {
	return time.Now().Add(time.Duration(c.offset.Load())).In(c.zone).Format(time.DateOnly)
}

// catalog0037 保留经办、终审和核验必需的原目录，按业务添加独立授权项。
func (o formalOptions0037) catalog0037(items []object) []object {
	rows := formalCatalog0037(items)
	if o.Extend != nil {
		return o.Extend(rows)
	}
	return rows
}
