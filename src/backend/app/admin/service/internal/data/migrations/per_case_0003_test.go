// 升级前只读盘点验收：按实际目录分流，结构指纹不包含随机模式名或业务数据。
package migrations

import (
	"database/sql"
	"regexp"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// per0003FingerprintPattern 限定摘要为 64 位小写十六进制。
var per0003FingerprintPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// TestPER0003InspectPERStages 空库、仅建表和同名残表必须准确分流。
func TestPER0003InspectPERStages(t *testing.T) {
	t.Run("空库", func(t *testing.T) {
		requirePER0003Inventory(t, isolatedDB(t), "EMPTY")
	})
	// 仅有表或存在同名残表都不能作为完整安装。
	t.Run("仅Ent表", func(t *testing.T) {
		db := isolatedDB(t)
		checkOK(t, migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db)).Create(t.Context()))
		requirePER0003Inventory(t, db, "PARTIAL")
	})
	t.Run("同名残表", func(t *testing.T) {
		db := isolatedDB(t)
		mustExec(t, db, "CREATE TABLE hcm_per_batch(id bigint)")
		requirePER0003Inventory(t, db, "PARTIAL")
	})
}

// TestPER0003InspectPERFingerprint 完整结构跨随机模式一致，业务行和只读盘点不改变结果。
func TestPER0003InspectPERFingerprint(t *testing.T) {
	left, right := isolatedDB(t), isolatedDB(t)
	orgInstall(t, left)
	orgInstall(t, right)
	objects := per0003ObjectCount(t, left)
	want := requirePER0003Inventory(t, left, "0010")
	got := requirePER0003Inventory(t, right, "0010")
	requirePER0003SameFingerprint(t, want.Fingerprint, got.Fingerprint)
	seedBook(t, left)
	after := requirePER0003Inventory(t, left, "0010")
	requirePER0003SameFingerprint(t, want.Fingerprint, after.Fingerprint)
	requirePER0003Unchanged(t, left, objects)
}

// TestPER0003InspectPERCatalogDamage 同名对象及可读残缺目录均不得冒充完整 0010。
func TestPER0003InspectPERCatalogDamage(t *testing.T) {
	cases := map[string]string{
		"列类型":  `ALTER TABLE hcm_per_batch ALTER COLUMN kind TYPE text`,
		"默认值":  `ALTER TABLE hcm_per_person ALTER COLUMN created_at DROP DEFAULT`,
		"同名索引": `DROP INDEX ux_per_batch_command; CREATE INDEX ux_per_batch_command ON hcm_per_batch(tenant_id)`,
		"同名约束": `ALTER TABLE hcm_per_batch DROP CONSTRAINT ck_per_batch; ALTER TABLE hcm_per_batch ADD CONSTRAINT ck_per_batch CHECK (id>0)`,
		"触发器":  `DROP TRIGGER tr_per_batch_history ON hcm_per_batch`,
		"函数体":  `CREATE OR REPLACE FUNCTION per_safe_issues(doc jsonb) RETURNS boolean LANGUAGE sql IMMUTABLE STRICT AS $check$ SELECT true $check$`,
	}
	for name, ddl := range cases {
		t.Run(name, func(t *testing.T) { requirePER0003Damaged(t, isolatedDB(t), ddl) })
	}
}

// requirePER0003Inventory 核对分流、摘要格式及本轮不返回租户明细的边界。
func requirePER0003Inventory(t *testing.T, db *sql.DB, stage string) PERInventory {
	t.Helper()
	got, err := InspectPER(t.Context(), db)
	checkOK(t, err)
	if got.Stage != stage {
		t.Fatalf("盘点阶段为 %s，期望 %s", got.Stage, stage)
	}
	// 结构检查不带出企业账面。
	if !per0003FingerprintPattern.MatchString(got.Fingerprint) {
		t.Fatal("结构指纹不是 64 位小写十六进制")
	}
	if len(got.Tenants) != 0 {
		t.Fatal("本轮结构盘点不应返回租户明细")
	}
	return got
}

// requirePER0003SameFingerprint 相同结构必须得到完全相同的摘要。
func requirePER0003SameFingerprint(t *testing.T, want, got string) {
	t.Helper()
	if got != want {
		t.Fatal("相同结构指纹不一致，或指纹混入了模式名或业务数据")
	}
}

// requirePER0003Damaged 完整基线发生任一目录差异后必须转为 PARTIAL 并改变指纹。
func requirePER0003Damaged(t *testing.T, db *sql.DB, ddl string) {
	t.Helper()
	orgInstall(t, db)
	before := requirePER0003Inventory(t, db, "0010")
	mustExec(t, db, ddl)
	after := requirePER0003Inventory(t, db, "PARTIAL")
	if after.Fingerprint == before.Fingerprint {
		t.Fatal("目录残缺或篡改后结构指纹未改变")
	}
}

// requirePER0003Unchanged 盘点前后目录对象及合成业务行均保持不变。
func requirePER0003Unchanged(t *testing.T, db *sql.DB, objects string) {
	t.Helper()
	if got := per0003ObjectCount(t, db); got != objects {
		t.Fatal("只读盘点改变了数据库目录")
	}
	var rows int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM hcm_book").Scan(&rows))
	if rows != 3 {
		t.Fatal("只读盘点改变了合成业务行")
	}
}

// per0003ObjectCount 汇总当前随机模式的目录对象数量，用于核对盘点只读性。
func per0003ObjectCount(t *testing.T, db *sql.DB) string {
	t.Helper()
	var got string
	// 同一查询统计各类对象，前后对比可发现盘点副作用。
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT concat_ws(':',
 (SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace),
 (SELECT count(*) FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid
  WHERE c.relnamespace=current_schema()::regnamespace AND a.attnum>0 AND NOT a.attisdropped),
 (SELECT count(*) FROM pg_attrdef d JOIN pg_class c ON c.oid=d.adrelid WHERE c.relnamespace=current_schema()::regnamespace),
 (SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid=i.indrelid WHERE c.relnamespace=current_schema()::regnamespace),
 (SELECT count(*) FROM pg_constraint WHERE connamespace=current_schema()::regnamespace),
 (SELECT count(*) FROM pg_trigger tr JOIN pg_class c ON c.oid=tr.tgrelid
  WHERE c.relnamespace=current_schema()::regnamespace AND NOT tr.tgisinternal),
 (SELECT count(*) FROM pg_proc WHERE pronamespace=current_schema()::regnamespace))`).Scan(&got))
	return got
}
