// 冻结试算只报告差异，不能代替切换审批，也不补造旧事实。
package migrations

import (
	"context"
	"database/sql"
	"maps"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// PERTrial 固定一次只读快照内的企业账面及未核准项。
type PERTrial struct {
	PERTenantInventory                  // 结构摘要、业务摘要和水位
	Gaps               map[string]int64 // 非零缺项或冲突的分类计数
}

// ReconcilePER 仅在已核查的冻结窗口按企业试算，任何失败都不交付部分结果。
func ReconcilePER(ctx context.Context, db *sql.DB, tenant int64, f PERFence) (PERTrial, error) {
	if tenant <= 0 || VerifyPERFence(ctx, db, f) != nil {
		return PERTrial{}, errPERGate
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return PERTrial{}, errPERGate
	}
	defer cleanup.Finish(tx.Rollback)
	// 盘点和全部对账只用同一快照。
	ledger, err := trialLedger8(ctx, tx, tenant)
	if err != nil || ledger.Leases != 0 {
		return PERTrial{}, errPERGate
	}
	gaps, err := trialGaps8(ctx, tx, tenant)
	if err != nil {
		return PERTrial{}, errPERGate
	}
	return PERTrial{ledger, gaps}, nil
}

// trialLedger8 未完成扩展或无法定位的企业一律隔离，不能按零缺项处理。
func trialLedger8(ctx context.Context, tx *sql.Tx, tenant int64) (PERTenantInventory, error) {
	inv, err := inspectPER(ctx, tx)
	if err != nil || inv.Stage != "0010" || inv.Fingerprint != per0007TrustedFingerprint {
		return PERTenantInventory{}, errPERGate
	}
	rows, err := readPERTenants(ctx, tx, inv.Fingerprint)
	if err != nil {
		return PERTenantInventory{}, errPERGate
	}
	// 这里只筛选同一查询的企业结果。
	for _, row := range rows {
		if row.Tenant == tenant {
			return row, nil
		}
	}
	return PERTenantInventory{}, errPERGate
}

// trialGaps8 各来源分别计数，未映射的旧月件不能用临近日回执替代。
func trialGaps8(ctx context.Context, tx *sql.Tx, tenant int64) (map[string]int64, error) {
	gaps, err := staffGaps8(ctx, tx, tenant)
	if err != nil {
		return nil, errPERGate
	}
	work, err := workGaps8(ctx, tx, tenant)
	if err != nil {
		return nil, errPERGate
	}
	archive, err := archiveGaps8(ctx, tx, tenant)
	if err != nil {
		return nil, errPERGate
	}
	// 差异类别互斥，不回传企业内的具体行。
	maps.Copy(gaps, work)
	maps.Copy(gaps, archive)
	scan := workGapScan8{ctx: ctx, tx: tx, tenant: tenant, gaps: gaps}
	return gaps, scan.legacy()
}

// legacy 核实恢复后旧件及原始月回执。
func (scan workGapScan8) legacy() error {
	if err := scan.restoreGaps(); err != nil {
		return errPERGate
	}
	const legacy = `SELECT count(*) FROM hcm_per_handoff WHERE tenant_id=$1 AND format_code='LEGACY'`
	return scan.add("LEGACY_RECEIPT", legacy)
}
