// 人事增量与既有约束在同一个串行安装事务中生效。
package migrations

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
)

// personDDL 在 Ent 建立人员、号码及核准规则后安装身份约束。
//
//go:embed 0007_person.sql
var personDDL string

// employmentDDL 保护人事雇佣与任职期间，安装顺序在永久人员之后。
//
//go:embed 0008_employment.sql
var employmentDDL string

// effectDDL 将人事受理与审计纳入既有安装事务。
//
//go:embed 0009_per_effect.sql
var effectDDL string

// batchDDL 在原始人员和来源约束之后登记文件受理。
//
//go:embed 0010_per_batch.sql
var batchDDL string

// guardMarkers 交叉核对切换专属的函数、触发器与跨组外键，不依赖单一标记。
const guardMarkers = `SELECT EXISTS(SELECT FROM pg_trigger WHERE
 (tgrelid=to_regclass('hcm_task') AND tgname='per_pool_revision') OR
 (tgrelid=to_regclass('hcm_per_policy') AND tgname='tr_per_policy_continuity'))
 OR EXISTS(SELECT FROM pg_proc WHERE pronamespace=current_schema()::regnamespace
  AND proname IN ('per_policy_continuity','per_policy_transition','per_seat_replacement','per_seat_owned'))
 OR EXISTS(SELECT FROM pg_constraint WHERE connamespace=current_schema()::regnamespace
  AND conname IN ('fk_per_docket_parent','fk_per_secret_person_id','fk_per_policy_closed','ck_decision_roles',
                  'ex_per_seat_segment'))
 -- Ent 初装也有四列键，仅凭键宽不能证明完成过受控切换。
 OR EXISTS(SELECT FROM pg_proc WHERE pronamespace=current_schema()::regnamespace
  AND proname ~ '^per_(policy_|seat_|pool_|actor_|series_floor|slice_origin)')`

// resumeOrInstall 常规路径只重装已切换的结构，绝不把兼容库提前升级。
func resumeOrInstall(ctx context.Context, tx *sql.Tx) error {
	// 与显式切换先取同一把锁，等前一事务提交后才判定安装路径。
	if _, err := tx.ExecContext(ctx, "LOCK TABLE hcm_tenant_guard IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return fmt.Errorf("锁定 HCM 表，请先完成 Ent 迁移: %w", err)
	}
	var guarded bool
	if err := tx.QueryRowContext(ctx, guardMarkers).Scan(&guarded); err != nil {
		return err
	}
	// 任何剩余保护都必须按目标目录重核。
	if guarded {
		return installGuarded(ctx, tx)
	}
	return install(ctx, tx)
}

// installPER 只执行项目随包提供的固定人事增量。
func installPER(ctx context.Context, tx *sql.Tx) error {
	// 任一身份约束失败，整个安装事务回滚。
	if _, err := tx.ExecContext(ctx, perInstallSQL(personDDL)); err != nil {
		return fmt.Errorf("人员与号码约束: %w", err)
	}
	// 以已有人员为锚点安装雇佣与占用约束。
	if _, err := tx.ExecContext(ctx, perInstallSQL(employmentDDL)); err != nil {
		return fmt.Errorf("雇佣与任职约束: %w", err)
	}
	// 受理依赖平台审批和人事任职表。
	if _, err := tx.ExecContext(ctx, perInstallSQL(effectDDL)); err != nil {
		return fmt.Errorf("人事受理与审计: %w", err)
	}
	// 文件批次依赖命令、原修订和任职段。
	if _, err := tx.ExecContext(ctx, perInstallSQL(batchDDL)); err != nil {
		return fmt.Errorf("人事文件批次约束: %w", err)
	}
	return nil
}
