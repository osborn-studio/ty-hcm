// SQLite 内存夹具和 PostgreSQL 使用同一份生成定义，旧账号必须保持空停止来源。
package migrations

import (
	"database/sql"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
	_ "modernc.org/sqlite"
)

// TestPER0004SQLiteDefaults 直接写入不含扩展列的旧记录，核数据库默认值及任务池恰一目标。
func TestPER0004SQLiteDefaults(t *testing.T) {
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	checkOK(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { checkOK(t, db.Close()) })
	checkOK(t, migrate.NewSchema(entsql.OpenDB(dialect.SQLite, db)).Create(t.Context()))
	mustExec(t, db, "INSERT INTO hcm_account_epoch(user_id) VALUES (1)")
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT version=1 AND stop_sources='[]' FROM hcm_account_epoch WHERE user_id=1").Scan(&ok))
	if !ok {
		t.Fatal("兼容账号初始版本或空停止来源不符")
	}
	checkSQLitePool0004(t, db)
}

// checkSQLitePool0004 合法目标必须可写，双空及双非空必须命中指定检查约束。
func checkSQLitePool0004(t *testing.T, db *sql.DB) {
	const add = `INSERT INTO hcm_per_task_pool(tenant_id,book_id,task_id,review_id,generation,member_id,binding_id,actor_key,source_key,basis_digest)
 VALUES(1,1,?,?,1,1,1,'actor','self',?)`
	digest := strings.Repeat("a", 64)
	checkOK(t, execPER0004(t, db, add, 1, nil, digest))
	checkOK(t, execPER0004(t, db, add, nil, 2, digest))
	// 选择不同的目标号，防止唯一约束掩盖互斥校验。
	empty := execPER0004(t, db, add, nil, nil, digest)
	both := execPER0004(t, db, add, 3, 4, digest)
	if empty == nil || both == nil || !strings.Contains(empty.Error(), "ck_per_pool_target") || !strings.Contains(both.Error(), "ck_per_pool_target") {
		t.Fatal("目标互斥检查未生效")
	}
}
