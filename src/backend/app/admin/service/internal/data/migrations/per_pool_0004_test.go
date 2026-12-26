// 0004 任务池兼容扩展：pool_mode 默认关闭，旧组织指定任务的指定语义不变。
package migrations

import (
	"database/sql"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// per0004OrgCaseWrite 组织原单沿用原组织事项编码，对象键由原单号派生以保持企业内唯一。
const per0004OrgCaseWrite = `INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES($1,1,1,'UPDATE','org-'||$1::bigint::text,'company')`

// per0004RevisionWrite 首修订由原绑定经办，表单版本与载荷均为合成值。
const per0004RevisionWrite = `INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,
 owner_member_id,owner_binding_id,form_key,form_version,payload) VALUES($1,1,1,$1,1,1,1,'org','v1','{}')`

// per0004DesignatedWrite 旧组织指定任务的原写法：应办、实办及绑定齐备，不提及新增列。
const per0004DesignatedWrite = `INSERT INTO hcm_task(tenant_id,book_id,revision_id,step_no,node_code,
 resolution,state,principal_member_id,assignee_member_id,assignee_binding_id) VALUES(1,1,$1,1,'leader','{}','OPEN',1,2,2)`

// per0004DesignatedRead 只回读旧组织任务的指定结果，不涉及新增列。
const per0004DesignatedRead = `SELECT state,principal_member_id,assignee_member_id,assignee_binding_id
 FROM hcm_task WHERE tenant_id=1 AND book_id=1 AND revision_id=$1`

// per0004PoolModeRead 按企业和账套限定，回读指定任务的池化开关。
const per0004PoolModeRead = `SELECT pool_mode FROM hcm_task WHERE tenant_id=1 AND book_id=1 AND revision_id=$1`

// per0004PoolColumnRead 逐字段读取 pool_mode 的类型、非空属性和默认表达式。
const per0004PoolColumnRead = `SELECT format_type(a.atttypid,a.atttypmod),a.attnotnull,pg_get_expr(d.adbin,d.adrelid)
 FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
 WHERE a.attrelid='hcm_task'::regclass AND a.attname=$1 AND NOT a.attisdropped`

// per0004UnassignedWrite 应办、实办及绑定全空的组织 OPEN 任务。
const per0004UnassignedWrite = `INSERT INTO hcm_task(tenant_id,book_id,revision_id,step_no,node_code,
 resolution,state) VALUES(1,1,$1,1,'leader','{}','OPEN')`

// per0004PooledOffWrite 显式写入 pool_mode=false，非池化任务不得借此绕过原约束。
const per0004PooledOffWrite = `INSERT INTO hcm_task(tenant_id,book_id,revision_id,step_no,node_code,
 resolution,state,pool_mode) VALUES(1,1,$1,1,'leader','{}','OPEN',false)`

// TestPER0004TaskPoolModeDefault pool_mode 默认关闭，旧组织指定任务语义不变。
func TestPER0004TaskPoolModeDefault(t *testing.T) {
	db := per0004OrgTaskDB(t)
	// 既有行为回归：指定任务按原写法入库并原样回读，未指定人的 OPEN 任务仍被拒绝。
	per0004WriteDesignated(t, db, 41)
	per0004RequireDesignated(t, db, 41)
	per0004RequireCheckRejected(t, db, per0004UnassignedWrite, 42)
	// 新增预期：未提及 pool_mode 时默认 false，列为非空布尔并带默认表达式。
	per0004RequirePoolMode(t, db, 41)
	per0004RequirePoolColumn(t, db)
	// 显式关闭池化时，原指定约束同样不得被绕过。
	per0004RequireCheckRejected(t, db, per0004PooledOffWrite, 42)
}

// per0004OrgTaskDB 沿用 orgDB 的真实 PostgreSQL 安装，并复用原账套与绑定夹具。
func per0004OrgTaskDB(t *testing.T) *sql.DB {
	t.Helper()
	db := orgDB(t)
	seedBook(t, db)
	// 两条组织原单各带首修订，分别承载指定任务与未指定反例。
	per0004OrgCase(t, db, 41)
	per0004OrgCase(t, db, 42)
	return db
}

// per0004OrgCase 原单与首修订延迟互引，必须在同一事务内按绑定参数写入。
func per0004OrgCase(t *testing.T, db *sql.DB, id int64) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 先写组织原单，再写同一企业账套下的首修订。
	_, err = tx.ExecContext(t.Context(), per0004OrgCaseWrite, id)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), per0004RevisionWrite, id)
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// per0004WriteDesignated 按旧组织指定任务的原写法写入，不提及新增列。
func per0004WriteDesignated(t *testing.T, db *sql.DB, revision int64) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), per0004DesignatedWrite, revision)
	checkOK(t, err)
}

// per0004RequireDesignated 回读的指定结果必须与原写法一致，置空会在扫描阶段直接失败。
func per0004RequireDesignated(t *testing.T, db *sql.DB, revision int64) {
	t.Helper()
	var state string
	var principal, assignee, binding int64
	checkOK(t, db.QueryRowContext(t.Context(), per0004DesignatedRead, revision).Scan(&state, &principal, &assignee, &binding))
	// 应办、实办与绑定均不得因兼容扩展而改写。
	if state != "OPEN" || principal != 1 || assignee != 2 || binding != 2 {
		t.Fatal("旧组织指定任务语义改变")
	}
}

// per0004RequirePoolMode 新增列未显式写入时必须回读为 false，空值或缺列在扫描阶段失败。
func per0004RequirePoolMode(t *testing.T, db *sql.DB, revision int64) {
	t.Helper()
	var pooled bool
	checkOK(t, db.QueryRowContext(t.Context(), per0004PoolModeRead, revision).Scan(&pooled))
	if pooled {
		t.Fatal("pool_mode 默认必须为 false")
	}
}

// per0004RequirePoolColumn 逐字段核对 pool_mode：布尔类型、非空、默认表达式为 false。
func per0004RequirePoolColumn(t *testing.T, db *sql.DB) {
	t.Helper()
	var kind string
	var notNull bool
	var fallback sql.NullString
	checkOK(t, db.QueryRowContext(t.Context(), per0004PoolColumnRead, "pool_mode").Scan(&kind, &notNull, &fallback))
	// 任一项不符都说明兼容列定义偏离设计 15.2。
	if kind != "boolean" || !notNull || !fallback.Valid || fallback.String != "false" {
		t.Fatalf("pool_mode 列定义不符：type=%s notNull=%t default=%q", kind, notNull, fallback.String)
	}
}

// per0004RequireCheckRejected 是 expectState 的绑定参数版本：只接受检查约束违反，不接受语法或连接故障。
func per0004RequireCheckRejected(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	var code interface{ SQLState() string }
	// 只有 SQLSTATE 23514 才证明原约束仍在拦截。
	if !errors.As(err, &code) || code.SQLState() != "23514" {
		t.Fatalf("期望 SQLSTATE 23514，得到 %v", err)
	}
}
