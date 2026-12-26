//go:build perload

// 0069 仅在 OpenTest 自建的两个随机模式内演练同版许可与约束安装。
package localdb

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// guard69 来自第 1 批已签认的 0011 目录，待 b01 公开同源指纹函数后复用。
const guard69 = "2fffed19f5c2e677b992f912b0dd2adbcf30d1f9bd6eaead71c5268d2e48fd17"

// install69 只认本机独立测试库，不连接运行中的应用及共用验收库。
func install69(t *testing.T) *Database {
	t.Helper()
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || u.Port() == "" || u.Port() == "55488" || u.Port() == "15432" {
		t.Fatal("需独立回环测试库")
	}
	d, ref := compat69(t), compat69(t)
	p := perPermitFixture(t, d)
	p.Before, p.Restored = perRead(t, d), perRead(t, ref)
	p.Fence.Version, p.Created, p.Installed = "0011", p.Before.Fingerprint, guard69
	// 走正式授权入口并核实提交结果，不直接拼装安装语句。
	signPERPermit(t, p)
	if err = d.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v := perRead(t, d); v.Stage != "0011" || v.Fingerprint != guard69 {
		t.Fatal("保护未完整生效")
	}
	return d
}

// compat69 使用旧目录的兼容建表入口，两份空库分别读取账面。
func compat69(t *testing.T) *Database {
	t.Helper()
	d := perInstallFixture(t)
	if err := migrations.CreatePERCompatible(t.Context(), d.Client.Schema); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(t.Context(), d.db); err != nil {
		t.Fatal(err)
	}
	return d
}

// scale69 正式规模只允许显式脚本选择，常规测试不编译本文件。
type scale69 struct {
	people, stores int // 人员及门店
	spans, hires   int // 每人连续主职段数、另表新人登记数
}

// loadScale69 小样本保持相同的段结构和分店算法。
func loadScale69(full bool) scale69 {
	if full {
		return scale69{people: 10000, stores: 100, spans: 5, hires: 10000}
	}
	return scale69{people: 6, stores: 3, spans: 5, hires: 6}
}

// seed 先检查目标空库，合成业务关系在同一事务提交并触发延迟校验。
func (s scale69) seed(ctx context.Context, d *Database) error {
	if s != loadScale69(false) && s != loadScale69(true) {
		return errors.New("规模不符")
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = s.insert(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// insert 不读取存量资料，不从原有员工复制字段。
func (s scale69) insert(ctx context.Context, tx *sql.Tx) error {
	var ok bool
	const guard = `SELECT current_database()='plat_test' AND current_schema() ~ '^plat_[a-z0-9]+$'
	AND NOT EXISTS(SELECT FROM hcm_tenant_guard) AND NOT EXISTS(SELECT FROM sys_org_units)`
	if err := tx.QueryRowContext(ctx, guard).Scan(&ok); err != nil || !ok {
		return errors.New("仅限空白隔离模式")
	}
	// 所有语句只接收固定规模，不接收任意 SQL 或标识。
	for _, q := range s.queries() {
		if _, err := tx.ExecContext(ctx, q.text, q.args...); err != nil {
			return err
		}
	}
	return nil
}
