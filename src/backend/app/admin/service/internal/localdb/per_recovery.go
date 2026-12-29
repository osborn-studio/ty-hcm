// 恢复复清只能在不与正常写入共享活动事务的隔离库中执行，无法判定时拒绝。
package localdb

import (
	"context"
	"errors"
)

// errRecoveryBusy 表示当前库存在其他会话或未决事务，不能认定写入已停。
var errRecoveryBusy = errors.New("恢复库存在活动写入会话")

// recoverySessionBlocks 仅放过可确认正在自动维护的进程，任一字段不可见时仍阻断。
const recoverySessionBlocks = `(backend_type, state) IS DISTINCT FROM ('autovacuum worker', 'active')`

// CheckRecoveryIsolation 要求恢复库没有其他客户端、复制进程或未决事务。
func (d *Database) CheckRecoveryIsolation(ctx context.Context) error {
	if d == nil || d.db == nil || ctx == nil {
		return errRecoveryBusy
	}
	// 只读系统目录，检查其他会话和已脱离会话的预备事务。
	const q = `SELECT NOT EXISTS (
		SELECT FROM pg_catalog.pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()
		AND ` + recoverySessionBlocks + `
	) AND NOT EXISTS (
		SELECT FROM pg_catalog.pg_prepared_xacts WHERE database = current_database()
	)`
	var clean bool
	if err := d.db.QueryRowContext(ctx, q).Scan(&clean); err != nil || !clean {
		return errRecoveryBusy
	}
	return nil
}
