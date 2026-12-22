// 独立 PostgreSQL 模式回归排他约束、真实日期和事务回滚。
package adminwrite_test

import (
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/localdb"
)

// TestPostgresHandover 仅允许使用独立测试库，退出时回收本次创建的测试模式。
func TestPostgresHandover(t *testing.T) {
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未配置本地独立测试库")
	}
	db, err := localdb.OpenTest(t.Context(), dsn)
	expect(t, err, nil)
	t.Cleanup(db.Close)
	// 验证真实 PostgreSQL 外键和时段约束。
	expect(t, db.Prepare(t.Context()), nil)
	f := prepare(t, db.Client)
	verifyHandover(t, f)
	f.checkGrant(t)
}
