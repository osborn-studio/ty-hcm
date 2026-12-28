// 恢复复清只能在不与正常写入共享活动事务的隔离库中执行，无法判定时拒绝。
package localdb

import (
	"context"
	"errors"
)

// errRecoveryBusy 表示当前库存在其他活动或未结束写入事务，不能认定写入已停。
var errRecoveryBusy = errors.New("恢复库存在活动写入会话")

// CheckRecoveryIsolation 检查当前数据库除本命令外没有活动或未结束事务的客户端会话。
func (d *Database) CheckRecoveryIsolation(ctx context.Context) error {
	if d == nil || d.db == nil || ctx == nil {
		return errRecoveryBusy
	}
	// 状态不可见、活动会话和已准备未决的事务均不足以证明停写。
	const q = `SELECT NOT EXISTS (
		SELECT FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()
		AND (backend_type IS NULL OR state IS NULL OR state <> 'idle' OR xact_start IS NOT NULL)
	) AND NOT EXISTS (
		SELECT FROM pg_prepared_xacts WHERE database = current_database()
	)`
	var clean bool
	if err := d.db.QueryRowContext(ctx, q).Scan(&clean); err != nil || !clean {
		return errRecoveryBusy
	}
	return nil
}
