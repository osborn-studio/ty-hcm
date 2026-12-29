// 恢复时只排除状态明确的自动维护进程，其他客户端即使空闲也不能共用恢复库。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERRecoveryIdleClient 持有一个无事务的真实空闲客户端，释放它之后恢复库才可通过。
func TestPERRecoveryIdleClient(t *testing.T) {
	d := perInstallFixture(t)
	ctx := t.Context()
	other, err := d.db.Conn(ctx)
	require.NoError(t, err)
	// 强制门禁使用另一个连接，且检查完毕后不再保留空闲会话。
	d.db.SetMaxIdleConns(0)
	err = d.CheckRecoveryIsolation(ctx)
	require.NoError(t, other.Close())
	require.ErrorIs(t, err, errRecoveryBusy)
	require.NoError(t, d.CheckRecoveryIsolation(ctx))
}

// TestPERRecoverySession 用固定的进程快照验证同一条数据库判定规则，不依赖自动清理的调度时点。
func TestPERRecoverySession(t *testing.T) {
	d := perInstallFixture(t)
	// 逐行对比预期，规则返回 NULL 也算不匹配。
	const q = `SELECT count(*) FROM (VALUES
		('autovacuum worker','active',false), ('autovacuum worker',NULL,true),
		('autovacuum worker','disabled',true), (NULL,'active',true), (NULL,NULL,true),
		('client backend','active',true), ('client backend','idle',true),
		('client backend','idle in transaction',true), ('client backend',NULL,true),
		('logical replication apply worker','idle',true), ('logical replication worker','active',true),
		('background worker','active',true)
	) AS activity(backend_type,state,blocked) WHERE blocked IS DISTINCT FROM (` + recoverySessionBlocks + `)`
	var mismatches int
	require.NoError(t, d.db.QueryRowContext(t.Context(), q).Scan(&mismatches))
	require.Zero(t, mismatches)
}
