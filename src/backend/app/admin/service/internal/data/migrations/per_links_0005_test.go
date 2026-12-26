// 核对材料关联的隔离试装结果。
package migrations

import (
	"strings"
	"testing"

	"github.com/lib/pq"
)

// TestPER0005References 通过实际目录逐表核对资料链引用的归属保护，禁止级联删除历史。
func TestPER0005References(t *testing.T) {
	db := materialTrialDB(t)
	const q = `WITH required AS (
 SELECT * FROM unnest($1::text[],$2::text[]) AS r(tab,col))
 SELECT count(*) FROM required r WHERE NOT EXISTS (
 SELECT FROM pg_constraint c JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=ANY(c.conkey)
 WHERE c.contype='f' AND c.convalidated AND c.confdeltype='a' AND c.connamespace=current_schema()::regnamespace
 AND c.conrelid=to_regclass('hcm_per_'||r.tab) AND a.attname=r.col)`
	tables, columns := referenceKeys5()
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), q, pq.Array(tables), pq.Array(columns)).Scan(&n))
	// 每条目标都应有真实外键。
	if n != 0 {
		t.Fatal("缺少归属保护的引用数", n)
	}
}

// referenceKeys5 不把逻辑引用和后继卡才建的跟进表当作已安装对象。
func referenceKeys5() ([]string, []string) {
	var tables, columns []string
	for name, keys := range map[string]string{
		"asset": "tenant_id secret_id file_ref_id artifact_id", "recognition": "tenant_id asset_id result_secret_id",
		"view_log":    "book_id user_id binding_id case_id person_id secret_id revision_id task_id pool_id review_id asset_id",
		"stewardship": "tenant_id member_id binding_id start_command_id end_command_id",
		"upload":      "book_id member_id binding_id command_id root_id batch_id asset_id", "part": "book_id upload_id",
		"hold": "tenant_id prior_id retention_id", "archive_map": "tenant_id command_id secret_id",
	} {
		// 一次性组织平行参数数组，不逐行查询。
		for _, col := range strings.Fields(keys) {
			tables = append(tables, name)
			columns = append(columns, col)
		}
	}
	return tables, columns
}
