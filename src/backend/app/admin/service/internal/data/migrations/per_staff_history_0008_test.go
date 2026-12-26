// 合并只解析历史根，不能据此改写主号或真受理顺序。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0008StaffHistory 以不同生效日证明断档、重叠和公司号替代不能冒充覆盖。
func TestPER0008StaffHistory(t *testing.T) {
	db := perSupportDB(t)
	seedPERAudit(t, db)
	seedPERBatches(t, db)
	seedHistoricFiles5(t, db)
	seedStaffGapBase8(t, db)
	seedStaffGapRows8(t, db)
	// 历史工作属于合并前的人，不丢失合法的原主号。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_staff_use SET person_id=$1 WHERE id=$2`, 12, 201))
	staffGapCount8(t, db, "STAFF_USE", 1)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_staff_use SET valid_until=$1 WHERE id=$2`, "2028-02-29", 201))
	staffGapCount8(t, db, "STAFF_USE", 2)
	requireStaffHistory8(t, db)
}

// requireStaffHistory8 同一时刻同一受理号不可由内码强排，受理序与发号最大值独立。
func requireStaffHistory8(t *testing.T, db *sql.DB) {
	t.Helper()
	const dup = `INSERT INTO hcm_per_number_hold
 (id,tenant_id,case_id,series_id,revision_id,accept_no,accepted_at,accept_seq,generation,state,ended_at)
 VALUES(306,1,2,11,2,'A-1','2028-01-01 10:00Z',2,1,'RETURNED','2028-01-01 12:00Z')`
	mustExec(t, db, dup)
	staffGapCount8(t, db, "ACCEPT_ORDER", 4)
	staffGapCount8(t, db, "SERIES_WATERMARK", 1)
	// 另有未替代的并列主号时，任何一条都不能单独证明唯一性。
	mustExec(t, db, `INSERT INTO hcm_per_staff_use
 (id,tenant_id,company_key,person_id,employment_id,owner_id,role,valid_from,origin_book_id,revision_id)
 VALUES (207,1,'C2',12,NULL,102,'COMPANY','2028-02-02',1,1)`)
	staffGapCount8(t, db, "STAFF_USE", 3)
}

// staffGapCount8 每次观察都是独立只读事务。
func staffGapCount8(t *testing.T, db *sql.DB, key string, n int64) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	checkOK(t, err)
	got, err := staffGaps8(t.Context(), tx, 1)
	checkOK(t, tx.Rollback())
	checkOK(t, err)
	if got[key] != n {
		t.Fatalf("%s 差异数 %d，期望 %d", key, got[key], n)
	}
}
