// Package migrations 在 Ent 创建基础表后补充 PostgreSQL 的复合引用及区间约束。
package migrations

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
)

// identityDDL 只包含受控版本的身份授权约束，无外部输入。
//
//go:embed 0002_identity.sql
var identityDDL string

// flowDDL 补齐业务单据、任务与幂等键。
//
//go:embed 0003_flow.sql
var flowDDL string

// booksDDL 维护单树多账套的复合引用和有效期。
//
//go:embed 0004_books.sql
var booksDDL string

// orgDDL 在 Ent 创建组织核准历史后补齐业务日与平台编号约束。
//
//go:embed 0005_org.sql
var orgDDL string

// directDDL 保存个人直授对应的企业、成员、账号及绑定约束。
//
//go:embed 0006_direct.sql
var directDDL string

// Apply 在同一事务中串行安装补充约束，遇错整批回滚，允许重复应用。
func Apply(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("缺少 PostgreSQL 连接")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始 HCM 迁移: %w", err)
	}
	// 所有 DDL 都在事务内。已提交事务不需要再次回滚。
	defer cleanup.Finish(tx.Rollback)
	if err = resumeOrInstall(ctx, tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("提交 HCM 迁移: %w", err)
	}
	return nil
}

// install 固定加锁顺序，避免两个进程同时为同一批表新增约束。
func install(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "LOCK TABLE hcm_tenant_guard IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return fmt.Errorf("锁定 HCM 表，请先完成 Ent 迁移: %w", err)
	}
	if _, err := tx.ExecContext(ctx, identityDDL); err != nil {
		return fmt.Errorf("身份授权约束: %w", err)
	}
	if _, err := tx.ExecContext(ctx, flowDDL); err != nil {
		return fmt.Errorf("审批与审计约束: %w", err)
	}
	// 基础身份和审批就绪后再核账套引用。
	if _, err := tx.ExecContext(ctx, booksDDL); err != nil {
		return fmt.Errorf("核算映射约束: %w", err)
	}
	return installOrganization(ctx, tx)
}

// installOrganization 组织历史和账套映射使用同一安装事务。
func installOrganization(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, orgDDL); err != nil {
		return fmt.Errorf("组织历史约束: %w", err)
	}
	// 个人直授只引用已创建的账号及人员绑定。
	if _, err := tx.ExecContext(ctx, directDDL); err != nil {
		return fmt.Errorf("个人直授约束: %w", err)
	}
	return installPER(ctx, tx)
}
