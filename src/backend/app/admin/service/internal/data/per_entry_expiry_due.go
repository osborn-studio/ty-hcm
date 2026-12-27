// 专号到期停用由唯一服务的定时轮次领取，每个任务在同一企业锁内单独提交。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryExpiryBatch 单轮最多领取的到期任务数，余下留给下一轮。
const entryExpiryBatch = 100

// EntryExpiryNow 取数据库时刻作为定时轮次的唯一基准，控制行缺失时不退回本地时钟。
func EntryExpiryNow(ctx context.Context, db *ent.Client) (time.Time, error) {
	if db == nil {
		return time.Time{}, roles.ErrInvalid
	}
	tx, err := db.Tx(ctx)
	if err != nil {
		return time.Time{}, err
	}
	defer cleanup.Finish(tx.Rollback)
	// 定时任务跨企业统一按数据库时刻领取，取首个控制行锁定基准。
	ids, err := tx.HcmTenantGuard.Query().Order(ent.Asc(hcmtenantguard.FieldID)).Limit(1).IDs(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if len(ids) != 1 {
		return time.Time{}, roles.ErrNotFound
	}
	return roles.CurrentTime(ctx, tx, uint32(ids[0]))
}

// RunDueEntryExpiry 定时入口：只按任务类别和到期时刻领取，逐份独立事务，单份失败不影响其余。
func RunDueEntryExpiry(ctx context.Context, db *ent.Client, at time.Time) (int, error) {
	if db == nil || at.IsZero() {
		return 0, roles.ErrInvalid
	}
	tasks, err := dueEntryExpiryTasks(ctx, db, at)
	if err != nil {
		return 0, err
	}
	done, failure := 0, error(nil)
	for _, task := range tasks {
		err = roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error { return RunEntryExpiry(ctx, tx, task, at) }).Err
		// 已处理、被其他轮次领取或凭据变化的任务留待下一轮核实。
		if err == nil {
			done++
		} else if failure == nil {
			failure = fmt.Errorf("专号到期任务 %d: %w", task.ID, err)
		}
	}
	return done, failure
}

// dueEntryExpiryTasks 入队时刻只作粗筛，锁内仍按原入口、代次和期限重算。
func dueEntryExpiryTasks(ctx context.Context, db *ent.Client, at time.Time) ([]*ent.HcmPerDelivery, error) {
	return db.HcmPerDelivery.Query().Where(d.Kind("ENTRY_EXPIRY"), d.State("PENDING"), d.NextAtLTE(at),
		d.Or(d.LeaseUntilIsNil(), d.LeaseUntilLTE(at))).Order(ent.Asc(d.FieldID)).Limit(entryExpiryBatch).All(ctx)
}
