// 在独立测试模式检查启动上限，不改变 PostgreSQL 配置。
package localdb

import (
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0004Pool 默认和显式上限均受数据库可用总量约束。
func TestPERPage0004Pool(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("需专用本机测试库")
	}
	t.Setenv("PLAT_DB_MAX_OPEN_CONNS", "")
	db, err := OpenTest(t.Context(), raw)
	require.NoError(t, err)
	defer db.Close()
	var total int
	require.NoError(t, db.db.QueryRowContext(t.Context(), "SHOW max_connections").Scan(&total))
	require.Equal(t, min(30, total/3), db.db.Stats().MaxOpenConnections)
	checkPoolSetting(t, raw, total/3)
}

// checkPoolSetting 拒绝无上限、非整数、负数及超过三分之一的值。
func checkPoolSetting(t *testing.T, raw string, limit int) {
	t.Helper()
	t.Setenv("PLAT_DB_MAX_OPEN_CONNS", strconv.Itoa(limit))
	db, err := OpenTest(t.Context(), raw)
	require.NoError(t, err)
	require.Equal(t, limit, db.db.Stats().MaxOpenConnections)
	db.Close()
	// 显式值超限时拒绝连接，不能退回默认值。
	for _, value := range []string{"0", "-1", "1.5", "abc", strconv.Itoa(limit + 1)} {
		t.Setenv("PLAT_DB_MAX_OPEN_CONNS", value)
		db, err := OpenTest(t.Context(), raw)
		if db != nil {
			db.Close()
		}
		require.ErrorContains(t, err, "PLAT_DB_MAX_OPEN_CONNS")
	}
}
