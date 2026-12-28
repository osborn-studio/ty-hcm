// 定时入口只领取已到期的专号停用任务，提前、其他投递和重复轮次均不处理。
package data

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
)

// dueEntryCase 定时到期测试的隔离上下文、任务和到期时刻。
type dueEntryCase struct {
	ctx  context.Context     // 测试上下文
	db   *ent.Client         // 隔离库
	task *ent.HcmPerDelivery // 到期任务
	due  time.Time           // 到期时刻
}

// dueEntryExpiry 取出取消事务落下的到期任务及其到期时刻。
func dueEntryExpiry(t *testing.T) dueEntryCase {
	t.Helper()
	ctx, c, _ := cancelledEntry(t)
	// 后台任务按企业控制行取锁，隔离夹具补同企业的最小控制行。
	tid := c.Tenant.Query().OnlyX(ctx).ID
	c.HcmTenantGuard.Create().SetID(int64(tid)).ExecX(ctx)
	task := c.HcmPerDelivery.Query().Where(d.Kind("ENTRY_EXPIRY")).OnlyX(ctx)
	return dueEntryCase{ctx: ctx, db: c, task: task, due: task.NextAt}
}

// TestPER0024ExpiryDue 定时轮次在到期前不处理，到期后只处理一次并确认任务。
func TestPER0024ExpiryDue(t *testing.T) {
	f := dueEntryExpiry(t)
	// 提前一微秒不得停用，任务保持待办。
	done, err := RunDueEntryExpiry(f.ctx, f.db, f.due.Add(-time.Microsecond))
	require.NoError(t, err)
	require.Zero(t, done)
	require.Equal(t, "PENDING", f.db.HcmPerDelivery.GetX(f.ctx, f.task.ID).State)
	// 满期后只停用一次，同一任务不会再次领取。
	done, err = RunDueEntryExpiry(f.ctx, f.db, f.due)
	require.NoError(t, err)
	require.Equal(t, 1, done)
	require.Equal(t, "CONFIRMED", f.db.HcmPerDelivery.GetX(f.ctx, f.task.ID).State)
	require.Equal(t, "DISABLED", string(*f.db.User.Query().OnlyX(f.ctx).Status))
	requireExpiryOnce(t, f)
}

// requireExpiryOnce 同一任务再次轮次不处理，且入职通知不受影响。
func requireExpiryOnce(t *testing.T, f dueEntryCase) {
	t.Helper()
	done, err := RunDueEntryExpiry(f.ctx, f.db, f.due.Add(time.Minute))
	require.NoError(t, err)
	require.Zero(t, done)
	// 同一账套的入职通知不属于到期任务，保持原状态。
	notify := f.db.HcmPerDelivery.Query().Where(d.Kind("NOTIFY")).OnlyX(f.ctx)
	require.Equal(t, "PENDING", notify.State)
}
