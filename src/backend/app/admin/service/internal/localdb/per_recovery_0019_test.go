// 0019 隔离恢复：旧版 0010 备份恢复到空模式后，按实际目录补迁移，并重核索引、指纹、退役身份及封闭清单。
package localdb

import (
	"bytes"
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"testing"

	"github.com/lib/pq"

	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// recovery19 准备 0010 库、合成密文/用途及一条已封闭用途。
func recovery19(t *testing.T) (*Database, migrations.PERPermit) {
	t.Helper()
	d, p := staged19(t)
	if _, err := d.db.ExecContext(t.Context(), materialBase); err != nil {
		t.Fatal("合成来源建立失败", err)
	}
	if _, err := d.db.ExecContext(t.Context(), legacy19); err != nil {
		t.Fatal("合成旧密文建立失败", err)
	}
	// 已封闭用途用于恢复后核对封闭清单和时间不变。
	if _, err := d.db.ExecContext(t.Context(), `UPDATE hcm_per_retention SET state='CLOSED', closed_at='2026-02-01T00:00:00Z' WHERE id=20`); err != nil {
		t.Fatal("封闭用途建立失败", err)
	}
	return d, p
}

// schema19 返回本次随机模式名。
func schema19(t *testing.T, db *sql.DB) string {
	t.Helper()
	var name string
	if err := db.QueryRowContext(t.Context(), "SELECT current_schema()").Scan(&name); err != nil || name == "" {
		t.Fatal("读取测试模式失败")
	}
	return name
}

// pgTool19 只接受显式回环 plat_test，子进程不继承其他 PostgreSQL 参数。
func pgTool19(t *testing.T, tool string, args ...string) *exec.Cmd {
	t.Helper()
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || u.Port() == "" || u.User.Username() == "" {
		t.Fatal("需要显式回环专库")
	}
	secret, _ := u.User.Password()
	cmd := exec.CommandContext(t.Context(), tool, args...)
	cmd.Env = []string{"PGHOST=" + u.Hostname(), "PGPORT=" + u.Port(), "PGUSER=" + u.User.Username(), "PGPASSWORD=" + secret,
		"PGDATABASE=plat_test", "PGSSLMODE=disable", "PGCONNECT_TIMEOUT=5", "PGPASSFILE=/dev/null", "PATH=" + os.Getenv("PATH")}
	return cmd
}

// backup19 只归档应用刚创建的模式；恢复前先清空同名模式，模拟空隔离库。
func backup19(t *testing.T, d *Database) []byte {
	t.Helper()
	// 先按模式归档，失败时不记录返回载荷。
	name := schema19(t, d.db)
	out, err := pgTool19(t, "pg_dump", "-w", "-Fc", "--no-owner", "--no-privileges", "--strict-names", "--schema", name).Output()
	if err != nil || len(out) == 0 {
		t.Fatal("隔离备份失败")
	}
	// 清空同名模式，模拟从备份恢复到空隔离库。
	if _, err = d.db.ExecContext(t.Context(), "DROP SCHEMA "+pq.QuoteIdentifier(name)+" CASCADE"); err != nil {
		t.Fatal("清空恢复目标失败")
	}
	if _, err = d.db.ExecContext(t.Context(), "CREATE SCHEMA "+pq.QuoteIdentifier(name)); err != nil {
		t.Fatal("重建恢复目标失败")
	}
	// 单事务恢复，避免半截目录被当成可用。
	cmd := pgTool19(t, "pg_restore", "-w", "--dbname=plat_test", "--no-owner", "--no-privileges", "--single-transaction", "--schema", name)
	cmd.Stdin = bytes.NewReader(out)
	if err = cmd.Run(); err != nil {
		t.Fatal("隔离恢复失败")
	}
	return out
}

// closed19 读取已封闭用途的状态、时间和摘要，恢复迁移前后必须一致。
func closed19(t *testing.T, d *Database) string {
	t.Helper()
	var out string
	if err := d.db.QueryRowContext(t.Context(), `SELECT state||'|'||coalesce(closed_at::text,'')||'|'||scope_key FROM hcm_per_retention WHERE id=20`).Scan(&out); err != nil {
		t.Fatal("读取封闭清单失败")
	}
	return out
}

// retired19 退役身份必须仍存在且禁止登录，不能因恢复又获得写资格。
func retired19(t *testing.T, d *Database, roles []string) {
	t.Helper()
	for _, role := range roles {
		var ok bool
		if err := d.db.QueryRowContext(t.Context(), `SELECT NOT r.rolcanlogin AND NOT EXISTS (
 SELECT FROM pg_stat_activity a WHERE a.usesysid=r.oid) FROM pg_roles r WHERE r.rolname=$1`, role).Scan(&ok); err != nil || !ok {
			t.Fatalf("退役身份 %s 可登录或缺失", role)
		}
	}
}

// same19 恢复或迁移后的目录与账面必须与备份前逐项一致。
func same19(t *testing.T, want, got migrations.PERInventory) {
	t.Helper()
	if got.Stage != want.Stage || got.Fingerprint != want.Fingerprint || len(migrations.PERDrift(want, got)) != 0 {
		t.Fatal("恢复或迁移后的目录与账面不符")
	}
}

// TestPER0019RecoveryMigrate 旧版备份恢复到空模式后，按实际 0010 目录补迁移，并重核索引、指纹、退役身份及封闭清单。
func TestPER0019RecoveryMigrate(t *testing.T) {
	// 准备 0010 合成库并记录备份前账面。
	d, p := recovery19(t)
	before, snapshot, closed := perRead(t, d), secretSnapshot19(t, d.db), closed19(t, d)
	// 备份到内存，清空后恢复，再与备份前逐项比对。
	backup19(t, d)
	same19(t, before, perRead(t, d))
	if secretSnapshot19(t, d.db) != snapshot || closed19(t, d) != closed {
		t.Fatal("恢复改变了旧密文、版号或封闭清单")
	}
	// 按恢复库实际 0010 目录签发许可并补迁移。
	if err := captured19(t, d, p); err != nil {
		t.Fatal("恢复库补迁移失败", err)
	}
	installed19(t, d)
	// 复核目标索引、指纹、退役身份和封闭清单。
	if secretIndex19(t, d).OID == 0 {
		t.Fatal("补迁移后查版索引缺失")
	}
	if secretSnapshot19(t, d.db) != snapshot || closed19(t, d) != closed {
		t.Fatal("迁移改变了旧密文、版号或封闭清单")
	}
	retired19(t, d, p.Fence.Retired)
}

// TestPER0019RecoveryRejectMismatch 恢复后封闭清单与签发账面不符时，补迁移必须失败并保持 0010。
func TestPER0019RecoveryRejectMismatch(t *testing.T) {
	d, p := recovery19(t)
	backup19(t, d)
	p.Before, p.Restored = perRead(t, d), perRead(t, d)
	p.Created, p.Installed = p.Before.Fingerprint, migrations.PERGuardFingerprint()
	p.Fence.Version = "0011"
	// 恢复后重开一条封闭用途，制造与签发账面不一致。
	if _, err := d.db.ExecContext(t.Context(), `UPDATE hcm_per_retention SET state='OPEN', closed_at=NULL WHERE id=20`); err != nil {
		t.Fatal("制造封闭清单差异失败")
	}
	signPERPermit(t, p)
	if d.Prepare(t.Context()) == nil {
		t.Fatal("封闭清单变化未阻断迁移")
	}
	if v := perRead(t, d); v.Stage != "0010" || secretIndex19(t, d).OID != 0 {
		t.Fatal("阻断后目录或索引发生变化")
	}
}
