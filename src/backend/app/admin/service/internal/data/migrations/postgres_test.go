// 真实 PostgreSQL 迁移验收。仅在专用空白测试库内创建临时模式。
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// TestHcmPostgres 使用新模式复测空库迁移、重复迁移、隔离和原子性。
func TestHcmPostgres(t *testing.T) {
	db := isolatedDB(t)
	ctx := t.Context()
	driver := entsql.OpenDB(dialect.Postgres, db)
	schema := migrate.NewSchema(driver)
	// 创建、追加约束后重复执行两次，保留用户数据。
	checkOK(t, schema.Create(ctx))
	checkOK(t, Apply(ctx, db))
	checkOK(t, schema.Create(ctx))
	checkOK(t, Apply(ctx, db))
	// 共享扩展不能依赖测试模式，否则并行回收会删除其他模式的索引和约束。
	var owner string
	checkOK(t, db.QueryRowContext(ctx, "SELECT extnamespace::regnamespace::text FROM pg_extension WHERE extname='btree_gist'").Scan(&owner))
	if owner != "public" {
		t.Fatal("共享扩展不在公共模式")
	}
	seedBook(t, db)
	t.Run("identity", func(t *testing.T) { verifyIdentity(t, db) })
	t.Run("scope", func(t *testing.T) { verifyScope(t, db) })
	t.Run("flow", func(t *testing.T) { verifyFlow(t, db) })
}

// checkOK 避免测试失败时回显连接字符串等敏感信息。
func checkOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// isolatedDSN 测试绑定独立库且禁止连接非本机服务。
func isolatedDSN(t *testing.T) *url.URL {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未设置 PLAT_TEST_DSN，跳过隔离库验证")
	}
	target, err := url.Parse(raw)
	if err != nil || (target.Path != "/plat_schema_test" && target.Path != "/plat_test") {
		t.Fatal("只能使用专用数据库")
	}
	addr, err := netip.ParseAddr(target.Hostname())
	if err != nil || !addr.IsLoopback() {
		t.Fatal("限定本机隔离库")
	}
	return target
}

// isolatedDB 每次测试使用随机生成的模式名，结束后只清理本次模式。
func isolatedDB(t *testing.T) *sql.DB {
	t.Helper()
	target := isolatedDSN(t)
	db := openDB(t, target)
	name := fmt.Sprintf("hcm_test_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(name)
	mustExec(t, db, "CREATE SCHEMA "+quoted)
	t.Cleanup(func() {
		_, err := db.ExecContext(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		checkOK(t, err)
	})
	// 为每个独立连接固定查询范围。
	q := target.Query()
	q.Set("search_path", name+",public")
	target.RawQuery = q.Encode()
	return openDB(t, target)
}

// openDB 核实实际连接目标后才发出 DDL。
func openDB(t *testing.T, target *url.URL) *sql.DB {
	db, err := sql.Open("postgres", target.String())
	if err != nil {
		t.Fatal("打开隔离测试库失败")
	}
	t.Cleanup(func() { checkOK(t, db.Close()) })
	var dbName string
	err = db.QueryRowContext(t.Context(), "SELECT current_database()").Scan(&dbName)
	if err != nil || "/"+dbName != target.Path {
		t.Fatal("隔离目标校验未通过")
	}
	return db
}

// mustExec 执行固定夹具或测试内部生成的模式名。
func mustExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query)
	checkOK(t, err)
}

// expectState 只接受指定的数据库错误，拒绝将语法/连接故障误判为通过。
func expectState(t *testing.T, db *sql.DB, query, want string) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query)
	var code interface{ SQLState() string }
	if !errors.As(err, &code) || code.SQLState() != want {
		t.Fatalf("期望 SQLSTATE %s，得到 %v", want, err)
	}
}

// seedBook 建立跨企业、跨账套、同企业异角色的合成记录。
func seedBook(t *testing.T, db *sql.DB) {
	mustExec(t, db, `INSERT INTO hcm_book(id,tenant_id,code,name,time_zone) VALUES
 (1,1,'A','一','UTC'),(2,1,'B','二','UTC'),(3,2,'A','三','UTC');
 INSERT INTO hcm_role_profile(role_id,tenant_id,name_key,state) VALUES
 (1,1,'hr','ENABLED'),(2,1,'staff','ENABLED'),(3,2,'hr','ENABLED');
 INSERT INTO hcm_account_epoch(user_id) VALUES (1),(2);
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at)
 VALUES (1,1,'A','A','2026-01-01'),(2,2,'B','B','2026-01-01')`)
}

// verifyIdentity 同名、平台编号上界、换绑历史与并发重名。
func verifyIdentity(t *testing.T, db *sql.DB) {
	expectState(t, db, "INSERT INTO hcm_role_profile(role_id,tenant_id,name_key) VALUES(4,1,'hr')", "23505")
	expectState(t, db, "INSERT INTO hcm_account_epoch(user_id) VALUES(4294967296)", "23514")
	// 先结束旧身份，再换绑新人员，不允许历史区间交叠。
	mustExec(t, db, `UPDATE hcm_person_binding SET ended_at='2026-02-01' WHERE id=1;
 UPDATE hcm_account_epoch SET version=version+1 WHERE user_id=1;
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at)
 VALUES(3,1,'C','C','2026-02-01')`)
	expectState(t, db, `INSERT INTO hcm_person_binding(user_id,person_key,evidence_ref,bound_at,ended_at,id)
 VALUES(1,'X','X','2026-01-05','2026-01-10',5)`, "23P01")
}

// verifyScope 关联必须属于同一企业、账套和角色。
func verifyScope(t *testing.T, db *sql.DB) {
	const assignment = `INSERT INTO hcm_assignment(id,tenant_id,book_id,role_id,membership_id,assigned_by,
 reason,valid_from,valid_until) VALUES `
	mustExec(t, db, assignment+"(1,1,1,1,11,2,'A','2026-01-01','2026-02-01')")
	expectState(t, db, assignment+"(2,1,1,1,11,2,'B','2026-01-31','2026-03-01')", "23P01")
	mustExec(t, db, assignment+"(3,1,1,1,11,2,'B','2026-02-01','2026-03-01')")
	expectState(t, db, assignment+"(4,1,3,1,12,2,'C','2026-01-01','2026-02-01')", "23503")
	expectState(t, db, assignment+"(5,1,1,3,12,2,'D','2026-01-01','2026-02-01')", "23503")
}
