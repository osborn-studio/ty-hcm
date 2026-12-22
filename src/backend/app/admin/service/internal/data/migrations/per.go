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

// installPER 只执行项目随包提供的固定人事增量。
func installPER(ctx context.Context, tx *sql.Tx) error {
	// 任一身份约束失败，整个安装事务回滚。
	if _, err := tx.ExecContext(ctx, personDDL); err != nil {
		return fmt.Errorf("人员与号码约束: %w", err)
	}
	// 以已有人员为锚点安装雇佣与占用约束。
	if _, err := tx.ExecContext(ctx, employmentDDL); err != nil {
		return fmt.Errorf("雇佣与任职约束: %w", err)
	}
	// 受理依赖平台审批和人事任职表。
	if _, err := tx.ExecContext(ctx, effectDDL); err != nil {
		return fmt.Errorf("人事受理与审计: %w", err)
	}
	// 文件批次依赖命令、原修订和任职段。
	if _, err := tx.ExecContext(ctx, batchDDL); err != nil {
		return fmt.Errorf("人事文件批次约束: %w", err)
	}
	return nil
}
