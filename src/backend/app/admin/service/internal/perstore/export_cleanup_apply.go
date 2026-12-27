// 单页清理在同一个事务内完成：锁定候选、批量核对、删除物理对象，最后才登记状态。
package perstore

import (
	"context"
	"errors"
	"os"
	"time"

	// 候选行锁只在 PostgreSQL 事务内有效，提交和回滚复用统一清理。
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportCleanupPlan 一页候选经批量核对和物理删除后的处置结论。
type exportCleanupPlan struct {
	at      time.Time             // 本次判定到期的时刻
	cursor  int64                 // 下一页游标，零表示其后没有候选
	active  exportActivePlan      // 到期未结原批的处置结论，失效通过后才放行其受理清单
	done    []exportCleanupObject // 已删除并等待登记的对象
	failure error                 // 未能删除的原因，对应对象保留原状态
}

// exportCleanupOutcome 单页提交后的结果。
type exportCleanupOutcome struct {
	count   int   // 已删除并登记为已清理的件数
	cursor  int64 // 下一页游标，零表示已到末尾或本页失败
	failure error // 未影响其他对象登记的物理删除失败
}

// cleanExportPage 锁定并处理一页候选，提交后返回清理件数和下一页游标。
func cleanExportPage(ctx context.Context, db *ent.Client, scan exportCleanupScan) (int, int64, error) {
	tx, err := db.Tx(ctx)
	// 事务开启失败时本页不作任何变更。
	if err != nil {
		return 0, 0, exportCleanupFailure("开启事务", err)
	}
	defer cleanup.Finish(tx.Rollback)
	out, err := cleanExportLocked(ctx, tx, scan)
	if err != nil {
		return 0, 0, err
	}
	// 提交失败时物理对象可能已删除，下一轮会把已不存在的对象补登记。
	if err = tx.Commit(); err != nil {
		return 0, 0, exportCleanupFailure("提交事务", err)
	}
	return out.count, out.cursor, out.failure
}

// cleanExportLocked 持有候选行锁期间完成核对、失效未结原批、物理删除与登记，行锁保持到事务结束。
func cleanExportLocked(ctx context.Context, tx *ent.Tx, scan exportCleanupScan) (exportCleanupOutcome, error) {
	rows, next, err := lockExportRows(ctx, tx, scan)
	if err != nil {
		return exportCleanupOutcome{}, exportCleanupFailure("锁定候选", err)
	}
	// 批量核对后只放行通过核对的对象，登记之前不改变任何文件状态。
	plan, err := exportCleanupPlanOf(ctx, tx, scan, rows)
	if err != nil {
		return exportCleanupOutcome{}, err
	}
	plan.cursor = next
	// 到期未结的原批在同一事务内先行失效，释放的同范围此后才能重新受理。
	if err = expireExportActive(ctx, tx, plan.at, plan.active.expire); err != nil {
		return exportCleanupOutcome{}, err
	}
	// 物理删除成功后才登记状态，失败对象保留原状态等待下一轮。
	if err = recordExportCleaned(ctx, tx, plan); err != nil {
		return exportCleanupOutcome{}, err
	}
	return plan.outcome(), nil
}

// lockExportRows 先定位首个真实资料任务，不持有业务行锁。企业锁内复查到期条件再锁定候选。
func lockExportRows(ctx context.Context, tx *ent.Tx, scan exportCleanupScan) ([]*ent.HcmPerArtifact, int64, error) {
	where := append(exportCleanupDue(scan.at), hcmperartifact.IDGT(scan.cursor))
	page, err := tx.HcmPerArtifact.Query().Where(where...).Order(ent.Asc(hcmperartifact.FieldID)).Limit(exportCleanupBatch).
		Select(hcmperartifact.FieldID, hcmperartifact.FieldTenantID).All(ctx)
	if err != nil || len(page) == 0 {
		return nil, 0, err
	}
	if _, err = roles.LockPersonnelJob(ctx, tx, page[0], nil); err != nil {
		return nil, 0, err
	}
	ids, next := exportTenantPage(page)
	where = append(where, hcmperartifact.TenantID(page[0].TenantID), hcmperartifact.IDIn(ids...))
	rows, err := tx.HcmPerArtifact.Query().Where(where...).Order(ent.Asc(hcmperartifact.FieldID)).
		ForUpdate(sql.WithLockAction(sql.SkipLocked)).All(ctx)
	return rows, next, err
}

// exportTenantPage 每次事务只处理连续的同企业候选，跨企业时从已检查的末项续扫。
func exportTenantPage(page []*ent.HcmPerArtifact) ([]int64, int64) {
	ids := make([]int64, 0, len(page))
	for _, row := range page {
		if row.TenantID != page[0].TenantID {
			return ids, ids[len(ids)-1]
		}
		ids = append(ids, row.ID)
	}
	return ids, exportPageCursor(page)
}

// exportCleanupPlanOf 批量读取并核对已锁定的候选，先核对未结原批，再删除通过核对的对象，全程不逐条查库。
func exportCleanupPlanOf(ctx context.Context, tx *ent.Tx, scan exportCleanupScan, rows []*ent.HcmPerArtifact) (exportCleanupPlan, error) {
	plan := exportCleanupPlan{at: scan.at}
	// 空页表示其后没有候选，不再读取任何关联数据。
	if len(rows) == 0 {
		return plan, nil
	}
	refs, err := loadExportRefs(ctx, tx, rows)
	if err != nil {
		return plan, err
	}
	// 未结原批先行锁定并批量核对，确认没有任何交付的原批才失效并放行其受理清单。
	plan.active, err = exportActivePlanOf(ctx, tx, scan.at, exportActivePage{rows: rows, batches: refs.batches})
	if err != nil {
		return plan, err
	}
	// 材料根已在入口确认可用，其中已不存在的对象视为上一轮删除已生效。
	plan.done, plan.failure = discardExportObjects(exportCleanupItems(plan.active.kept(rows), refs), scan.root)
	return plan, nil
}

// outcome 把本页处置结论换算为提交后的结果。
func (p exportCleanupPlan) outcome() exportCleanupOutcome {
	return exportCleanupOutcome{count: len(p.done), cursor: p.cursor, failure: p.failure}
}

// recordExportCleaned 只登记物理删除成功的记录，条件更新再次核对状态、归档引用与到期。
func recordExportCleaned(ctx context.Context, tx *ent.Tx, plan exportCleanupPlan) error {
	// 没有删除成功的对象时保持全部原状态。
	if len(plan.done) == 0 {
		return nil
	}
	// 行锁保证期间无人改动，受影响件数必须与删除成功的件数一致。
	where := append(exportCleanupDue(plan.at), hcmperartifact.IDIn(exportDoneIDs(plan.done)...))
	n, err := tx.HcmPerArtifact.Update().Where(where...).SetState(exportCleanupDone).AddVersion(1).Save(ctx)
	if err != nil {
		return exportCleanupFailure("登记状态", err)
	}
	if n != len(plan.done) {
		return exportCleanupFailure("登记状态", roles.ErrConflict)
	}
	return nil
}

// exportDoneIDs 收集本页实际删除成功的记录标识。
func exportDoneIDs(done []exportCleanupObject) []int64 {
	ids := make([]int64, 0, len(done))
	for _, item := range done {
		ids = append(ids, item.id)
	}
	return ids
}

// discardExportObjects 在已确认可用的私有材料根内逐个删除，单个失败不影响同页其他对象。
func discardExportObjects(items []exportCleanupObject, root *os.Root) ([]exportCleanupObject, error) {
	var done []exportCleanupObject
	var failure error
	// 失败对象不进入登记名单，保留原状态等待下一轮重试。
	for _, item := range items {
		if err := discardExportObject(root, item.obj); err != nil {
			failure = errors.Join(failure, err)
			continue
		}
		done = append(done, item)
	}
	return done, failure
}

// discardExportObject 先确认对象现状：已不存在视为上轮删除已生效，内容核实无误才复用统一删除入口。
func discardExportObject(root *os.Root, obj MaterialObject) error {
	// 已不存在的对象直接放行，非普通文件或内容漂移的对象不得删除。
	if err := exportObjectVerified(root, obj); err != nil {
		return err
	}
	// 与其他轮次并发删除同一对象时同样视为已删除。
	if err := obj.Discard(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return exportCleanupFailure("删除物理对象", err)
	}
	return nil
}

// exportObjectVerified 在已打开的材料根内核对受控对象：仅普通文件可删，大小和实际摘要须与登记一致。
func exportObjectVerified(root *os.Root, obj MaterialObject) error {
	info, err := root.Lstat(obj.Key)
	// 材料根可用而对象已不存在，说明物理删除先于登记完成。
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return exportCleanupFailure("核对物理对象", err)
	}
	// 符号链接和目录等非普通文件不是登记的受控对象，保留原状等待人工核对。
	if !info.Mode().IsRegular() {
		return exportCleanupFailure("核对物理对象", roles.ErrConflict)
	}
	// 实际内容与登记不符时绝不删除，返回受控失败并保持原文件和原状态。
	if _, err = obj.readVerified(root); err != nil {
		return exportCleanupFailure("核对物理对象", err)
	}
	return nil
}
