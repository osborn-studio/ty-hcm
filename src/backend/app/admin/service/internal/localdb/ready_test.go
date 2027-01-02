// 就绪检查只确认数据库能应答，标为 Database 的用例才连接本机测试库。
package localdb

import (
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReadyState 连接正常时通过，连接失败、已关闭或没有打开时都报错。
func TestReadyState(t *testing.T) {
	db := &Database{db: sql.OpenDB(&fakeDatabase{})}
	require.NoError(t, db.Ready(t.Context()))
	require.NoError(t, db.db.Close())
	require.Error(t, db.Ready(t.Context()))
	// 驱动报告的错误原样交给调用方分类，由调用方负责不外传。
	broken := errors.New("断开")
	db = &Database{db: sql.OpenDB(&fakeDatabase{err: broken})}
	defer func() { require.NoError(t, db.db.Close()) }()
	require.ErrorIs(t, db.Ready(t.Context()), broken)
	// 没有连接池的空句柄不能当作可用，也不能崩溃。
	require.Error(t, (&Database{}).Ready(t.Context()))
	var none *Database
	require.Error(t, none.Ready(t.Context()))
}

// TestDatabaseReady 在真实 PostgreSQL 上核对打开时可用、关闭后不可用。
func TestDatabaseReady(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	// 没有测试库时跳过，不能用开发库代替。
	if raw == "" {
		t.Skip("未提供专用测试库")
	}
	db, err := OpenTest(t.Context(), raw)
	require.NoError(t, err)
	// 中途失败时也回收本次模式，重复关闭没有影响。
	t.Cleanup(db.Close)
	require.NoError(t, db.Ready(t.Context()))
	db.Close()
	require.Error(t, db.Ready(t.Context()))
}
