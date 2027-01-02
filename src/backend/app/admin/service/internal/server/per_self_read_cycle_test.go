// 本人读单与办理方的真实互等：读单须先取企业控制行，再锁原单和登记查看记录。
package server_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER58SelfReadCycle 读单登记查看记录时，另一连接按企业、账套、原单的次序取锁也不能互等。
func TestPER58SelfReadCycle(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	d := x.register0037(t)
	v, self := x.selfOpen0035(t, d)
	x.selfBegin0037(t, v, self, v.selfRead0037(t, self))
	ctx, cancel := context.WithTimeout(viewer.NewSystemViewerContext(t.Context()), 15*time.Second)
	defer cancel()
	probe := &selfProbe53{db: x.db.Client, book: x.book.ID, item: d.CaseID}
	x.db.Client.HcmPerViewLog.Use(probe.onLog(ctx))
	// 读单即使靠重取成功，底层出现死锁仍算失败。
	defer func() {
		if !probe.checked.Load() || probe.deadlock.Load() {
			t.Error("本人读单与办理方形成 40P01，或未进入核对")
		}
	}()
	require.NotEmpty(t, v.selfRead0037(t, self)["values"])
}

// selfProbe53 两条真实连接只锁合成数据，不靠延时猜先后。
type selfProbe53 struct {
	db       *ent.Client // 当前隔离模式
	book     int64       // 办理账套
	item     int64       // 本人原单
	entered  atomic.Bool // 只核第一条查看记录
	checked  atomic.Bool // 已实际核对次序
	deadlock atomic.Bool // 任一方成为死锁受害者
}

// onLog 在读单事务写查看记录之前插入另一条连接的取锁。
func (p *selfProbe53) onLog(ctx context.Context) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, mu ent.Mutation) (ent.Value, error) {
			if !p.entered.CompareAndSwap(false, true) {
				return next.Mutate(c, mu)
			}
			return p.race(ctx, func() (ent.Value, error) { return next.Mutate(c, mu) })
		})
	}
}

// race 新次序下另一连接必须跳过企业行。只有旧次序能走到互等。
func (p *selfProbe53) race(ctx context.Context, save func() (ent.Value, error)) (ent.Value, error) {
	other, err := p.db.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(other.Rollback)
	ids, err := other.HcmTenantGuard.Query().Where(hcmtenantguard.ID(1)).ForUpdate(sql.WithLockAction(sql.SkipLocked)).IDs(ctx)
	if err != nil {
		return nil, err
	}
	p.checked.Store(true)
	if len(ids) == 0 {
		return save()
	}
	return p.cycle(ctx, other, save)
}

// cycle 办理方先持有账套再等原单，读单方持有原单再引用账套。
func (p *selfProbe53) cycle(ctx context.Context, other *ent.Tx, save func() (ent.Value, error)) (ent.Value, error) {
	if _, err := other.HcmBook.Query().Where(hcmbook.ID(p.book)).ForUpdate().OnlyID(ctx); err != nil {
		return nil, err
	}
	result := make(chan error, 1)
	go func() {
		_, err := other.HcmCase.Query().Where(hcmcase.ID(p.item)).ForUpdate().OnlyID(ctx)
		result <- err
	}()
	out, err := save()
	// 受害者的行锁由 PostgreSQL 自动释放，另一方随后返回。
	peer := <-result
	var state interface{ SQLState() string }
	if errors.As(errors.Join(err, peer), &state) && state.SQLState() == "40P01" {
		p.deadlock.Store(true)
	}
	return out, err
}
