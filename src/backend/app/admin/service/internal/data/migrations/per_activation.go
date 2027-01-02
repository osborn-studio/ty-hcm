// 目标保护与首轮建表的许可不能通用，全部读回与变更必须在一次表锁内完成。
package migrations

import (
	"context"
	"database/sql"
)

// guardSource 各代保护都只认已独立核准的完整目录。
func guardSource(fp string) bool {
	return fp == per0011TrustedFingerprint || fp == per0011IncrementFingerprint || fp == perSeatReleaseFingerprint ||
		fp == perRelationFingerprint || fp == perPaidMonthFingerprint || fp == perMultiOriginFingerprint || fp == perCardOwnerFingerprint ||
		fp == perRelationReturnFingerprint || fp == PERGuardFingerprint()
}

// guardTarget 起点限末版兼容库和已核准的保护库，签发目标只允许本次增量。
func (p PERPermit) guardTarget() bool {
	if p.Installed != PERGuardFingerprint() || p.Created != p.Before.Fingerprint {
		return false
	}
	return (p.Before.Stage == "0010" && p.Created == per0007TrustedFingerprint) ||
		(p.Before.Stage == "0011" && guardSource(p.Created))
}

// activateGuard 在已持有安装互斥的事务内冻结当前结构、账面和全部写者。
func (p PERPermit) activateGuard(ctx context.Context, tx *sql.Tx) error {
	if !p.guardTarget() || !p.acquire(ctx, tx) {
		return errPERGate
	}
	if _, err := tx.ExecContext(ctx, lockGuardDDL); err != nil {
		return errPERGate
	}
	if !p.guardMatches(ctx, tx, p.Created) || !p.clearGuard(ctx, tx) {
		return errPERGate
	}
	// 受控迁移不调用旧版 Ent，实际表和索引按签发目录验证。
	if installGuarded(ctx, tx) != nil || !p.guardMatches(ctx, tx, p.Installed) {
		return errPERGate
	}
	// 记录在最后一次签名账面复验之后，不越过安装事务。
	if err := p.markGrants(ctx, tx); err != nil {
		return errPERGate
	}
	return tx.Commit()
}

// guardMatches 当前结构必须与本阶段完全一致，归一化结构版本后每家企业仍需逐项相符。
func (p PERPermit) guardMatches(ctx context.Context, tx *sql.Tx, expected string) bool {
	inventory, err := inspectPER(ctx, tx)
	if err != nil || inventory.Fingerprint != expected {
		return false
	}
	rows, err := readPERTenants(ctx, tx, expected)
	if err != nil {
		return false
	}
	// 仅将阶段性结构差折算回旧摘要，不能忽略业务变化。
	for i := range rows {
		rows[i].Fingerprint = p.Before.Fingerprint
	}
	got := PERInventory{Fingerprint: p.Before.Fingerprint, Stage: p.Before.Stage, Tenants: rows}
	if !p.matches(got) || !p.valid() {
		return false
	}
	return checkPERFence(ctx, tx, p.Fence, "0011") == nil
}
