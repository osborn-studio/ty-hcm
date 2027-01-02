// 兼容结构到 0011 只有一个提交点。旧迁移脚本的同名函数必须在提交前覆盖。
package migrations

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
)

// lockGuardDDL 按固定顺序锁全部待转换表及相关账面。
//
//go:embed per_install_lock.sql
var lockGuardDDL string

// docketGuardDDL 汇合办理、审核和任务池约束。
//
//go:embed per_docket_references.sql
var docketGuardDDL string

// materialGuardDDL 按归属核实旧件、查阅与保留期。
//
//go:embed per_material_references.sql
var materialGuardDDL string

// periodGuardDDL 引用已安装的历史保护函数。
//
//go:embed per_period_references.sql
var periodGuardDDL string

// actionGuardDDL 补齐查验、交接和决定的复合引用。
//
//go:embed per_action_references.sql
var actionGuardDDL string

// guardDDL 统一复核待办和席位键，失败时回滚前述全部增量。
//
//go:embed 0011_per_guard.sql
var guardDDL string

// policyGuardDDL 覆盖旧政策版本函数和监听列。
//
//go:embed per_policy_guard.sql
var policyGuardDDL string

// seatExclusionDDL 仅在兼容目录初次切换时替换旧排他。
//
//go:embed per_seat_exclusion.sql
var seatExclusionDDL string

// seatGuardDDL 保护原发号、核准切片及替代占用。
//
//go:embed per_seat_guard.sql
var seatGuardDDL string

// integrityGuardDDL 从关联另一侧和重启账面复核触发器保护的业务关系。
//
//go:embed per_integrity_guard.sql
var integrityGuardDDL string

// incrementGuardDDL 集中登记密封资料索引与计数器改挂的增量。
//
//go:embed per_increment_guard.sql
var incrementGuardDDL string

// releaseGuardDDL 只允许实占在退还时收成空片。
//
//go:embed per_seat_release.sql
var releaseGuardDDL string

// relationGuardDDL 新关系轴使用封闭枚举，原雇佣历史照原文保存。
//
//go:embed per_relation_guard.sql
var relationGuardDDL string

// monthGuardDDL 月单发逐日补差按同一登记证据核验。
//
//go:embed per_paid_month.sql
var monthGuardDDL string

// recutGuardDDL 限核准的同工作多原单替代。
//
//go:embed per_recut_guard.sql
var recutGuardDDL string

// relationReturnDDL 在复查存量前安装整段免占的授权、切片与回读规则。
//
//go:embed per_relation_return.sql
var relationReturnDDL string

// seatReviewDDL 重装原件核对必须使用最后生效的替代规则。
//
//go:embed per_seat_review.sql
var seatReviewDDL string

// cardOwnerDDL 只准核准合并沿用原主同一份完整卡引用。
//
//go:embed per_card_owner.sql
var cardOwnerDDL string

// agentTokenDDL 只补 AI 工具的个人令牌表，不改动已有的表和函数。
//
//go:embed per_agent_token.sql
var agentTokenDDL string

// referenceCheckDDL 在已有外键的恢复库也逐项核验原件，不删除或重建外键。
//
//go:embed per_reference_check.sql
var referenceCheckDDL string

// installGuarded 只有显式切换或已经安装保护的实例进入本阶段。
func installGuarded(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, lockGuardDDL); err != nil {
		return fmt.Errorf("冻结切换表: %w", err)
	}
	before, err := inspectPER(ctx, tx)
	if err != nil || (before.Fingerprint != per0007TrustedFingerprint && before.Stage != "0011") {
		return errPERGate
	}
	// 顺序固定，旧触发器即使重新定义也不对外可见。
	if err = install(ctx, tx); err != nil {
		return err
	}
	if err = installGuardDDL(ctx, tx, before.Fingerprint); err != nil {
		return err
	}
	return verifyGuard(ctx, tx)
}

// verifyGuard 全部保护重建完毕后再核验规范目录。
func verifyGuard(ctx context.Context, tx *sql.Tx) error {
	after, err := inspectPER(ctx, tx)
	if err != nil {
		return err
	}
	if after.Stage != "0011" || after.Fingerprint != PERGuardFingerprint() {
		return fmt.Errorf("未核准保护目录 %s: %w", after.Fingerprint, errPERGate)
	}
	return nil
}

// baseGuardSQL 仅在锁内预检命中完整目录后调用，旧保护与新保护共用席位排他定义。
func baseGuardSQL(first bool) string {
	ddl := docketGuardDDL + "\n" + materialGuardDDL + "\n" + periodGuardDDL + "\n" + actionGuardDDL
	// 已核准的保护目录包含谓词、校验位和索引就绪状态，重启仍须复查所有存量事实。
	guards := referenceCheckDDL + "\n" + guardDDL + "\n" + policyGuardDDL
	if first {
		guards += "\n" + seatExclusionDDL
	}
	return ddl + "\n" + guards + "\n" + seatGuardDDL + "\n" + integrityGuardDDL
}

// installGuardDDL 仅执行编译时嵌入的固定脚本，不接收外部 SQL 片段。
func installGuardDDL(ctx context.Context, tx *sql.Tx, before string) error {
	const end = "\nSET CONSTRAINTS ALL IMMEDIATE;"
	ddl := baseGuardSQL(before == per0007TrustedFingerprint) + "\n" + incrementGuardDDL + "\n" + releaseGuardDDL + "\n" + relationGuardDDL + "\n" + monthGuardDDL
	ddl += "\n" + recutGuardDDL + "\n" + relationReturnDDL + "\n" + seatReviewDDL + "\n" + cardOwnerDDL + "\n" + agentTokenDDL
	_, err := tx.ExecContext(ctx, perInstallSQL(ddl+end))
	if err != nil {
		return fmt.Errorf("安装人事保护: %w", err)
	}
	return nil
}
