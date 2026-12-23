package data

import (
	"context"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// toConflictOr500 将 ent 唯一约束/约束冲突映射为 ErrorConflict(409),其余系统异常 ErrorInternalServerError(500)。
// 用于 Create/Clone 落库的 DB 唯一索引兜底(PRD §4.4 AC-08 / §4.5-4.8:名称/挂载/code 重复 → 409)。
func toConflictOr500(err error, conflictMsg, internalMsg string) error {
	// nil 直接放行
	if err == nil {
		return nil
	}
	// 唯一约束/约束冲突 → 409(DB 唯一索引兜底)
	if ent.IsConstraintError(err) {
		return adminV1.ErrorConflict("%s", conflictMsg)
	}
	// 其余系统异常 → 500(不吞)
	return adminV1.ErrorInternalServerError("%s", internalMsg)
}

// WithTx 在数据库事务中执行 fn:失败回滚,成功提交。
// 替代全仓复制的 defer-rollback-commit 12 行模板(参照 user_repo.go 范式),
// 供 QUE 多步写操作(引用态守卫/克隆/发布/差量同步)复用同一事务。
func WithTx(ctx context.Context, client *ent.Client, fn func(tx *ent.Tx) error) error {
	// 开启事务
	tx, err := client.Tx(ctx)
	if err != nil {
		return err
	}
	// defer 兜底回滚(已 Commit 后 Rollback 为 noop,安全)
	defer func() { _ = tx.Rollback() }()
	// 执行业务(若返回错误则触发 defer 回滚)
	if err := fn(tx); err != nil {
		return err
	}
	// 提交事务
	return tx.Commit()
}
