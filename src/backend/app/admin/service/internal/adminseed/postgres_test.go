// 通过独立 PostgreSQL 模式核实：非 UTC 账套的业务日写入真实 date 列后仍是账套当地日历日，
// 并覆盖控制行加锁、数据库时钟、外层回滚和重复初始化。未配置专用库时显式跳过，跳过不等于已验证。
package adminseed

import (
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// TestAdminSeedPostgresCalendar 真实 PostgreSQL 上，UTC 时刻或自带其他时区的时刻写入 date 列后回读为账套当地日历日。
func TestAdminSeedPostgresCalendar(t *testing.T) {
	client := postgresClient(t)
	for name, c := range zoneCases(t) {
		t.Run(name, func(t *testing.T) {
			// 同一隔离库内每个时区使用独立企业，全局目录由后续企业复用。
			checkZoneDays(t, prepare(t, client), c)
		})
	}
}

// TestAdminSeedPostgresAtomic 真实 PostgreSQL 上外层回滚无残留，同一企业再次初始化被拒绝且配置版本只推进一次。
func TestAdminSeedPostgresAtomic(t *testing.T) {
	f := prepare(t, postgresClient(t))
	in := f.input()
	// 外层在初始化之后失败回滚。
	_, err := f.seed(t, in, false)
	expect(t, err, nil)
	expectEmpty(t, f.residue(t))
	expectGuard(t, f, 1)
	id, err := f.seed(t, in, true)
	expect(t, err, nil)
	// 再次初始化必须拒绝，原账套、授权和审计保持唯一。
	_, err = f.seed(t, f.input(), true)
	expect(t, err, ErrConflict)
	initialEvent(t, f, in, id)
	expectGuard(t, f, 2)
}

// postgresClient 仅为当前测试申请隔离模式并建表，严禁使用开发库。
func postgresClient(t *testing.T) *ent.Client {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	// 未配置专用测试库时显式报告跳过。
	if raw == "" {
		t.Skip("未配置本地测试库")
	}
	db, err := localdb.OpenTest(t.Context(), raw)
	expect(t, err, nil)
	t.Cleanup(db.Close)
	// 只在隔离模式内建表并应用补充约束。
	expect(t, db.Prepare(t.Context()), nil)
	return db.Client
}
