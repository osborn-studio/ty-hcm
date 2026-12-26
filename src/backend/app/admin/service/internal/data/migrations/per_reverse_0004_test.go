// 登记、本人入口及发行历史的关联列反查索引验收，不依赖索引名称。
package migrations

import (
	"database/sql"
	"testing"

	"github.com/lib/pq"
)

// per0004ReverseIndexExpectation 描述表名、完整索引列序及是否仅覆盖未失效入口。
type per0004ReverseIndexExpectation struct {
	table   string // 物理表名
	columns string // 含企业或账套前缀的完整列序
	live    bool   // 是否要求 state 不等于 INVALID 的部分索引
}

// per0004ReverseIndexQuery 以系统目录核对有效索引的列序和谓词，一次返回全部缺口。
const per0004ReverseIndexQuery = `WITH expected AS (
 SELECT * FROM unnest($1::text[],$2::text[],$3::boolean[]) AS e(table_name,column_list,live_only)
), scoped AS MATERIALIZED (
 -- 先限定本模式，隔离其他测试同时拆除的索引。
 SELECT c.relname,i.indexrelid,i.indrelid,i.indnkeyatts,i.indpred,i.indisunique
 FROM pg_index i JOIN pg_class c ON c.oid=i.indrelid
 JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname=current_schema() AND i.indisvalid AND i.indisready
)
SELECT string_agg(e.table_name||'('||e.column_list||')',',' ORDER BY e.table_name,e.column_list)
FROM expected e WHERE NOT EXISTS (
 SELECT FROM scoped i WHERE i.relname=e.table_name
 -- 按真实键顺序逐列聚合，不把列名中的下划线当通配符。
 AND (SELECT string_agg(pg_get_indexdef(i.indexrelid,n,true),', ' ORDER BY n)
 FROM generate_series(1,i.indnkeyatts) AS n)=e.column_list
 AND ((NOT e.live_only AND i.indpred IS NULL) OR
  (e.live_only AND i.indisunique AND i.indpred IS NOT NULL AND
   pg_get_expr(i.indpred,i.indrelid)='((state)::text <> ''INVALID''::text)'))
)`

// TestPER0004AccountReferenceIndexes 所有关联列均可按实际企业或账套前缀反查。
func TestPER0004AccountReferenceIndexes(t *testing.T) {
	wants := []per0004ReverseIndexExpectation{
		{table: "hcm_per_registration", columns: "tenant_id, company_key"},
		{table: "hcm_per_registration", columns: "tenant_id, issue_book_id"},
		{table: "hcm_per_registration", columns: "tenant_id, issuer_member"},
		{table: "hcm_per_registration", columns: "tenant_id, template_id"},
		{table: "hcm_per_registration", columns: "tenant_id, alias_id"},
		{table: "hcm_per_entry_access", columns: "tenant_id, book_id, registration_id"},
		{table: "hcm_per_entry_access", columns: "tenant_id, book_id, member_id"},
		{table: "hcm_per_entry_access", columns: "tenant_id, book_id, binding_id"},
		// 未失效唯一按原单验证，绑定、成员及登记则覆盖全部历史。
		{table: "hcm_per_entry_access", columns: "tenant_id, book_id, case_id", live: true},
		{table: "hcm_per_activation", columns: "tenant_id, command_id"},
		{table: "hcm_per_activation", columns: "tenant_id, operator_id"},
	}
	requirePER0004ReverseIndexes(t, orgDB(t), wants)
}

// requirePER0004ReverseIndexes 在真实 PostgreSQL 随机模式中核对全部反查路径。
func requirePER0004ReverseIndexes(t *testing.T, db *sql.DB, wants []per0004ReverseIndexExpectation) {
	t.Helper()
	tables, columns, live := per0004ReverseIndexInputs(wants)
	var missing sql.NullString
	checkOK(t, db.QueryRowContext(t.Context(), per0004ReverseIndexQuery,
		pq.Array(tables), pq.Array(columns), pq.Array(live)).Scan(&missing))
	if missing.Valid {
		t.Fatal("关联列反查索引缺失、列序错误或谓词不符", missing.String)
	}
}

// per0004ReverseIndexInputs 将目录预期整理为单次集合查询参数，避免逐条查库。
func per0004ReverseIndexInputs(wants []per0004ReverseIndexExpectation) ([]string, []string, []bool) {
	tables := make([]string, 0, len(wants))
	columns := make([]string, 0, len(wants))
	live := make([]bool, 0, len(wants))
	// 仅整理内存参数，数据库索引在一条集合查询中核验。
	for _, want := range wants {
		tables = append(tables, want.table)
		columns = append(columns, want.columns)
		live = append(live, want.live)
	}
	return tables, columns, live
}

// TestPER0004LogicalReferences 核实记录、填写身份和公司均须能独立定位，不能依赖其他主体键。
func TestPER0004LogicalReferences(t *testing.T) {
	requirePER0004ReverseIndexes(t, orgDB(t), []per0004ReverseIndexExpectation{
		{table: "hcm_per_registration", columns: "tenant_id, verified_ref"},
		{table: "hcm_per_docket", columns: "tenant_id, book_id, writer_ref"},
		{table: "hcm_per_docket", columns: "tenant_id, book_id, company_key"},
		{table: "hcm_per_exclusion", columns: "tenant_id, company_key"},
		// 参与人和其代理人均可能不持有原单号。
		{table: "hcm_per_involvement", columns: "tenant_id, book_id, role_person_key"},
		{table: "hcm_per_involvement", columns: "tenant_id, book_id, role_principal_key"},
	})
}
