// 到期未结的原批经批量核对确认没有任何交付后，才在同一锁事务内失效并释放同范围互斥。
package perstore

import (
	"context"
	"slices"
	"time"

	// 原批行锁只在 PostgreSQL 事务内有效。
	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportActiveStates 仍占用同范围唯一约束的未结阶段，其文件不能按已结批次清理。
var exportActiveStates = []string{"RECEIVED", "CHECKING", "PROCESSING"}

// exportExpireStates 到期清理允许失效的未结阶段，核对中的批次只能由结果核验结办。
var exportExpireStates = []string{"RECEIVED", "PROCESSING"}

// exportBatchExpired 原批失效后的终态，不再占用同范围唯一约束。
const exportBatchExpired = "EXPIRED"

// exportManifestReady 就绪且未归档的受理清单，是可失效原批唯一允许存在的文件记录。
var exportManifestReady = hcmperartifact.And(hcmperartifact.Kind("MANIFEST"), hcmperartifact.State("READY"), hcmperartifact.ArchiveRefIsNil())

// exportActivePage 一页已锁定的候选及其批量读取的原批。
type exportActivePage struct {
	rows    []*ent.HcmPerArtifact      // 本页候选
	batches map[int64]*ent.HcmPerBatch // 候选涉及的原批
}

// exportActivePlan 一页候选涉及的未结原批处置结论。
type exportActivePlan struct {
	expire []*ent.HcmPerBatch // 批量核对通过、等待本事务失效的原批
	held   map[int64]bool     // 仍占用范围但不能失效的原批，其候选本轮保留
}

// exportBatchKeys 一组原批按企业、账套和标识汇总的去重范围。
type exportBatchKeys struct {
	tenants []int64 // 涉及的企业
	books   []int64 // 涉及的账套
	ids     []int64 // 涉及的原批标识
}

// exportBatchUse 一条足以证明原批已有交付或留存证据的文件记录或名册切片。
type exportBatchUse struct {
	BatchID int64 `json:"batch_id"` // 所属原批
}

// exportActivePlanOf 仍占用范围的原批先列为保留，到期未结的原批经锁定和批量核对后才进入失效名单。
func exportActivePlanOf(ctx context.Context, tx *ent.Tx, at time.Time, page exportActivePage) (exportActivePlan, error) {
	// 候选涉及的原批中只有本任务的未结批次需要处理，没有时不读取任何批次数据。
	opened, plan := exportActiveOpened(page)
	if len(opened) == 0 {
		return plan, nil
	}
	// 到期未结的原批一次锁定，再按企业账套和批次批量核对是否存在任何交付。
	locked, err := lockExportExpiring(ctx, tx, at, opened)
	if err != nil {
		return plan, err
	}
	plan.expire, err = exportUndelivered(ctx, tx, locked)
	return plan.release(), err
}

// exportActiveOpened 本任务的未结原批先全部列为保留，企业账套归属相符的候选声明才用于锁定。
func exportActiveOpened(page exportActivePage) ([]*ent.HcmPerBatch, exportActivePlan) {
	opened, plan := []*ent.HcmPerBatch{}, exportActivePlan{held: map[int64]bool{}}
	// 每条候选恰好对应一个原批，重复的原批在范围条件中自然去重。
	for _, row := range page.rows {
		batch := page.batches[row.BatchID]
		// 已结办或缺失的原批沿用既有核对口径。
		if batch == nil || !exportBatchOpen(batch) {
			continue
		}
		// 未结原批的文件先保留，跨企业账套的候选声明不能用于锁定或失效原批。
		plan.held[row.BatchID] = true
		if batch.TenantID == row.TenantID && batch.BookID == row.BookID {
			opened = append(opened, batch)
		}
	}
	return opened, plan
}

// exportBatchOpen 原批仍占用同范围且属于本任务时，其文件不能按已结批次清理。
func exportBatchOpen(batch *ent.HcmPerBatch) bool {
	return slices.Contains(exportActiveStates, batch.State) && slices.Contains(exportCleanupBatchKinds, batch.Kind)
}

// lockExportExpiring 按企业账套和批次锁定到期未结的原批，其他进程正在处理的原批自动跳过而不等待。
func lockExportExpiring(ctx context.Context, tx *ent.Tx, at time.Time, batches []*ent.HcmPerBatch) ([]*ent.HcmPerBatch, error) {
	locked, err := tx.HcmPerBatch.Query().Where(exportExpireWhere(at, batches)...).Order(ent.Asc(hcmperbatch.FieldID)).
		ForUpdate(sql.WithLockAction(sql.SkipLocked)).All(ctx)
	if err != nil {
		return nil, exportCleanupFailure("锁定原批", err)
	}
	return locked, nil
}

// exportExpireWhere 按企业账套和批次限定原批，同时要求阶段可失效、已经到期且租期为空或已过。
func exportExpireWhere(at time.Time, batches []*ent.HcmPerBatch) []predicate.HcmPerBatch {
	keys := newExportBatchKeys(batches)
	return []predicate.HcmPerBatch{hcmperbatch.TenantIDIn(keys.tenants...), hcmperbatch.BookIDIn(keys.books...), hcmperbatch.IDIn(keys.ids...),
		hcmperbatch.StateIn(exportExpireStates...), hcmperbatch.ExpiresAtLTE(at),
		// 尚未领取的原批没有租期，处理中的原批租期必须已经到期。
		hcmperbatch.Or(hcmperbatch.LeaseUntilIsNil(), hcmperbatch.LeaseUntilLTE(at))}
}

// exportUndelivered 按企业账套和批次批量核对已锁定的原批，只有除就绪受理清单外没有任何文件记录和名册切片的原批才可失效。
func exportUndelivered(ctx context.Context, tx *ent.Tx, locked []*ent.HcmPerBatch) ([]*ent.HcmPerBatch, error) {
	// 没有锁定的原批时不读取任何数据。
	if len(locked) == 0 {
		return nil, nil
	}
	conflicts, err := exportDeliveries(ctx, tx, newExportBatchKeys(locked))
	if err != nil {
		return nil, err
	}
	// 存在任何交付或留存证据的原批保留原状，既不失效也不删除其文件。
	return slices.DeleteFunc(slices.Clone(locked), func(b *ent.HcmPerBatch) bool { return conflicts[b.ID] }), nil
}

// exportDeliveries 一次读出挂有成品、非就绪清单、归档凭证或名册切片的原批标识。
func exportDeliveries(ctx context.Context, tx *ent.Tx, keys exportBatchKeys) (map[int64]bool, error) {
	// 除就绪且未归档的受理清单外，任何文件记录都算作交付或留存证据。
	var files, pieces []exportBatchUse
	err := tx.HcmPerArtifact.Query().Where(hcmperartifact.TenantIDIn(keys.tenants...), hcmperartifact.BookIDIn(keys.books...),
		hcmperartifact.BatchIDIn(keys.ids...), hcmperartifact.Not(exportManifestReady)).Select(hcmperartifact.FieldBatchID).Scan(ctx, &files)
	if err != nil {
		return nil, exportCleanupFailure("核对成品", err)
	}
	// 名册切片只允许追加，存在任何一片都说明原批已有交付。
	err = tx.HcmPerSlice.Query().Where(hcmperslice.TenantIDIn(keys.tenants...), hcmperslice.BookIDIn(keys.books...),
		hcmperslice.BatchIDIn(keys.ids...)).Select(hcmperslice.FieldBatchID).Scan(ctx, &pieces)
	if err != nil {
		return nil, exportCleanupFailure("核对切片", err)
	}
	return exportConflicts(files, pieces), nil
}

// exportConflicts 汇总存在交付或留存证据的原批标识。
func exportConflicts(groups ...[]exportBatchUse) map[int64]bool {
	conflicts := make(map[int64]bool)
	// 文件记录与名册切片的任何一条都足以构成证据。
	for _, group := range groups {
		for _, use := range group {
			conflicts[use.BatchID] = true
		}
	}
	return conflicts
}

// newExportBatchKeys 把一组原批的企业、账套和标识分别去重，供同一范围的查询和更新复用。
func newExportBatchKeys(batches []*ent.HcmPerBatch) exportBatchKeys {
	return exportBatchKeys{tenants: exportDistinct(batches, func(b *ent.HcmPerBatch) int64 { return b.TenantID }),
		books: exportDistinct(batches, func(b *ent.HcmPerBatch) int64 { return b.BookID }),
		ids:   exportDistinct(batches, func(b *ent.HcmPerBatch) int64 { return b.ID })}
}

// exportDistinct 按取值函数汇总去重后的标识，同批多份清单或同企业账套多批只保留一次。
func exportDistinct(batches []*ent.HcmPerBatch, pick func(*ent.HcmPerBatch) int64) []int64 {
	values, seen := make([]int64, 0, len(batches)), map[int64]bool{}
	// 顺序保留首次出现的取值，重复声明不再追加。
	for _, batch := range batches {
		if key := pick(batch); !seen[key] {
			values, seen[key] = append(values, key), true
		}
	}
	return values
}

// expireExportActive 按企业账套和批次条件更新核对通过的原批：失效、清租期、登记终结时刻并递增版本，同范围互斥随之释放。
func expireExportActive(ctx context.Context, tx *ent.Tx, at time.Time, batches []*ent.HcmPerBatch) error {
	// 没有可失效的原批时保持全部原状态。
	if len(batches) == 0 {
		return nil
	}
	// 阶段、到期与租期再次吻合才更新，原命令和受理凭据不作任何改动。
	n, err := tx.HcmPerBatch.Update().Where(exportExpireWhere(at, batches)...).SetState(exportBatchExpired).
		ClearLeaseUntil().SetFinishedAt(at).AddVersion(1).Save(ctx)
	if err != nil {
		return exportCleanupFailure("失效原批", err)
	}
	// 行锁保证期间无人改动，受影响件数必须与核对通过的原批一致。
	if n != len(batches) {
		return exportCleanupFailure("失效原批", roles.ErrConflict)
	}
	return nil
}

// kept 返回本轮可以进入删除名单的候选，不能失效的未结原批名下的文件继续保留。
func (p exportActivePlan) kept(rows []*ent.HcmPerArtifact) []*ent.HcmPerArtifact {
	kept := make([]*ent.HcmPerArtifact, 0, len(rows))
	// 已结批次沿用既有核对，未结批次只有本事务失效的原批才放行其受理清单。
	for _, row := range rows {
		if !p.held[row.BatchID] {
			kept = append(kept, row)
		}
	}
	return kept
}

// release 把核对通过的原批移出保留名单，它们随后在同一事务失效，受理清单才进入删除名单。
func (p exportActivePlan) release() exportActivePlan {
	// 失效失败时整页事务回滚，不会有任何清单被删除。
	for _, batch := range p.expire {
		delete(p.held, batch.ID)
	}
	return p
}
