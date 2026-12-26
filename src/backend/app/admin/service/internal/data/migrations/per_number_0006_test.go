// 企业号段、历史号主与保留数在真实 PostgreSQL 中按一条业务链核验。
package migrations

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

// per0006SeriesInsert 绑定号段合成数据，保留最后受理序的数据库默认值。
const per0006SeriesInsert = `INSERT INTO hcm_per_series
 (id,tenant_id,company_key,prefix,counter_id,verified_max,policy_id,checked_at,state,generation,check_revision_id,max_issued)
 VALUES($1,$2,'company-a','ACA',$3,(SELECT next_value-1 FROM hcm_per_counter WHERE tenant_id=$2 AND id=$3),$4,now(),'NORMAL',1,$5,0)`

// per0006HoldInsert 绑定保留数合成数据，可选号主和结束时刻保持空值。
const per0006HoldInsert = `INSERT INTO hcm_per_number_hold
 (id,tenant_id,case_id,series_id,revision_id,accept_no,accepted_at,accept_seq,generation,state)
 VALUES($1,$2,$3,$4,$5,$6,now(),$7,1,$8)`

// per0006OwnerInsert 绑定永久号主合成数据，同号跨企业使用相同文本。
const per0006OwnerInsert = `INSERT INTO hcm_per_staff_owner
 (id,tenant_id,company_key,staff_no,subject_key,proof_key,revision_id)
 VALUES($1,$2,'company-a','A00001',$3,$4,$5)`

// TestPER0006NumberHold 验证预留、退还、用毕、跨企业同号与永久禁重发。
func TestPER0006NumberHold(t *testing.T) {
	db := orgDB(t)
	// 先建立两企业各自独立的同名片段。
	seedPER0006Number(t, db)
	// 再核对三种未结束重复均被拒绝。
	reservePER0006Hold(t, db)
	// 退还原预留后允许同单换修订重新预留。
	returnPER0006Hold(t, db)
	// 用毕绑定首位号主，历史号码不得再次登记。
	consumePER0006Hold(t, db)
	// 最后核对显式唯一键、部分条件和保留数反查索引。
	checkPER0006Indexes(t, db)
}

// seedPER0006Number 建立两个企业的号段及原计数器依赖。
func seedPER0006Number(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_tenant_guard(tenant_id) VALUES($1),($2)`, 1, 2))
	seedPER0006Series(t, db, 81, 1)
	seedPER0006Series(t, db, 82, 2)
}

// seedPER0006Series 为单个企业建立同名片段，同一前缀由企业编号隔离。
func seedPER0006Series(t *testing.T, db *sql.DB, policyID, tenant int64) {
	t.Helper()
	const policy = `INSERT INTO hcm_per_policy
	 (id,tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from)
	 VALUES($1,$2,'NUMBER','company',1,'{"prefix":"P","width":6}','approval',repeat('a',64),'2028-01-01')`
	checkOK(t, execPER0004(t, db, policy, policyID, tenant))
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_per_counter(id,tenant_id,series_key,next_value,policy_id)
	 VALUES($1,$2,'company',2,$3)`, policyID, tenant, policyID))
	checkOK(t, execPER0004(t, db, per0006SeriesInsert, tenant*10+1, tenant, policyID, policyID, 900+tenant))
}

// reservePER0006Hold 同企业未结束单、受理序和修订分别保持唯一。
func reservePER0006Hold(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 101, 1, 1001, 11, 5001, "accept-1", 1, "RESERVED"))
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 201, 2, 1001, 21, 5001, "accept-1", 1, "RESERVED"))
	// 同单同号段仍有未结束行时，换修订或受理序也不能重占。
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1001, 11, 5002, "accept-2", 2, "RESERVED"), "23505")
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 103, 1, 1002, 11, 5002, "accept-2", 1, "RESERVED"), "23505")
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 104, 1, 1002, 11, 5001, "accept-2", 2, "RESERVED"), "23505")
	requirePER0006Reserved(t, db, 11, 1)
}

// returnPER0006Hold 退还原预留但保留历史，同单新修订可以取得新序。
func returnPER0006Hold(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_number_hold SET state='RETURNED',ended_at=now(),version=version+1 WHERE id=$1`, 101))
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1001, 11, 5002, "accept-2", 2, "RESERVED"))
	// 新预留尚未结束时，再次提交同单仍须拒绝。
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 103, 1, 1001, 11, 5003, "accept-3", 3, "RESERVED"), "23505")
	requirePER0006Reserved(t, db, 11, 1)
}

// consumePER0006Hold 用毕后关联原号主，同号重发与另一企业同号分开核验。
func consumePER0006Hold(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0006OwnerInsert, 301, 1, "person-a", "proof-a", 5002))
	checkOK(t, execPER0004(t, db, per0006OwnerInsert, 302, 2, "person-b", "proof-b", 5001))
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_number_hold SET state='USED',owner_id=$1,ended_at=now(),version=version+1 WHERE id=$2`, 301, 102))
	// 用毕不删除历史号主，任何后续同公司同号登记都被拒绝。
	requirePER0004SQLState(t, execPER0004(t, db, per0006OwnerInsert, 303, 1, "person-c", "proof-c", 5003), "23505")
	requirePER0006Reserved(t, db, 11, 0)
	checkPER0006Consumption(t, db)
}

// requirePER0006Reserved 按企业和号段反查仍在预留的数量。
func requirePER0006Reserved(t *testing.T, db *sql.DB, seriesID int64, want int) {
	t.Helper()
	var got int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_per_number_hold
	 WHERE tenant_id=1 AND series_id=$1 AND state='RESERVED' AND ended_at IS NULL`, seriesID).Scan(&got))
	// 有效计数只含预留中的行。
	if got != want {
		t.Fatalf("号段 %d 的有效预留数为 %d，期望 %d", seriesID, got, want)
	}
}

// checkPER0006Consumption 核对退还历史、用毕号主和另一企业预留仍完整。
func checkPER0006Consumption(t *testing.T, db *sql.DB) {
	t.Helper()
	var returned, used, other int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
	 count(*) FILTER(WHERE id=101 AND state='RETURNED' AND owner_id IS NULL AND ended_at IS NOT NULL),
	 count(*) FILTER(WHERE id=102 AND state='USED' AND owner_id=301 AND ended_at IS NOT NULL),
	 count(*) FILTER(WHERE id=201 AND state='RESERVED' AND tenant_id=2)
	 FROM hcm_per_number_hold`).Scan(&returned, &used, &other))
	// 结束的记录仍可按原号主查回。
	if returned != 1 || used != 1 || other != 1 {
		t.Fatalf("号段历史不符：退还=%d，用毕=%d，另一企业预留=%d", returned, used, other)
	}
}

// per0006IndexChecks 列出三表必须显式安装的唯一键和反查路径。
func per0006IndexChecks() map[string]string {
	return map[string]string{
		"ux_per_series_company":       "(tenant_id, company_key)",
		"ux_per_series_prefix":        "(tenant_id, prefix)",
		"ux_per_series_counter":       "(tenant_id, counter_id)",
		"ux_per_staff_owner_number":   "(tenant_id, company_key, staff_no)",
		"ix_per_staff_owner_subject":  "(tenant_id, subject_key, company_key)",
		"ux_per_number_hold_live":     "(tenant_id, case_id, series_id) WHERE (ended_at IS NULL)",
		"ux_per_number_hold_sequence": "(tenant_id, series_id, accept_seq)",
		"ux_per_number_hold_revision": "(tenant_id, series_id, revision_id)",
		"ix_per_number_hold_queue":    "(tenant_id, series_id, state, accepted_at, accept_seq)",
	}
}

// checkPER0006Indexes 核对唯一键、未结束条件和保留数反查的实际索引定义。
func checkPER0006Indexes(t *testing.T, db *sql.DB) {
	t.Helper()
	// 名称在同一模式中唯一。一次读取后核对全部定义和唯一性。
	const q = `SELECT jsonb_object_agg(indexname,indexdef) FROM pg_indexes WHERE schemaname=current_schema()
 AND tablename IN ('hcm_per_series','hcm_per_staff_owner','hcm_per_number_hold')`
	var raw []byte
	checkOK(t, db.QueryRowContext(t.Context(), q).Scan(&raw))
	var found map[string]string
	checkOK(t, json.Unmarshal(raw, &found))
	// 名称、唯一性和谓词均逐项校验。
	for name, definition := range per0006IndexChecks() {
		// 不接受同名但列序不同的索引。
		if !strings.Contains(found[name], definition) || strings.HasPrefix(name, "ux_") != strings.HasPrefix(found[name], "CREATE UNIQUE INDEX") {
			t.Fatalf("索引 %s 缺失或定义不符", name)
		}
	}
}
