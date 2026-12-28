// 无法按原指令执行的停权转人工，不制造成功回执，不影响暂时失败的任务重试。
package directory

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/roles"
)

// errManualCut 仅指原件无法自洽或必须跨账核实，普通锁冲突和数据库失败不属于此类。
var errManualCut = fmt.Errorf("停权依据须人工核实: %w", roles.ErrConflict)

// markManualCut 仅更新原任务，重新获取企业锁，按版本避免覆盖已处理、续租或已被替代的意图。
func markManualCut(ctx context.Context, db *ent.Client, task *ent.HcmPerDelivery) error {
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnelJob(ctx, tx, task, nil); err != nil {
			return err
		}
		if err := requireExitInventory(ctx, tx, task.TenantID); err != nil {
			return err
		}
		// 不动任何账号、来源和离职安排，只隔离当时确定异常的同一版本。
		now, err := roles.CurrentTime(ctx, tx, uint32(task.TenantID))
		if err != nil {
			return err
		}
		return tx.HcmPerDelivery.Update().Where(d.ID(task.ID), d.TenantID(task.TenantID), d.Kind("EXIT_CUT"), d.State("PENDING"),
			d.Version(task.Version), d.NextAtLTE(now), d.Or(d.LeaseUntilIsNil(), d.LeaseUntilLTE(now))).
			SetState("MANUAL").ClearLeaseUntil().AddVersion(1).SetUpdatedAt(now).Exec(ctx)
	}).Err
}
