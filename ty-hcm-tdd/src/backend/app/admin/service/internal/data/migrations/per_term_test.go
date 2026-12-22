// 雇佣状态按自然日半开区间衔接，不同任职轴可在同一期间并存。
package migrations

import (
	"database/sql"
	"testing"
)

// perInsertTerm 使用既有雇佣和原单修订建立合成任职属性。
const perInsertTerm = `INSERT INTO hcm_per_term
 (id,tenant_id,origin_book_id,revision_id,employment_id,axis,value_key,proof_ref,valid_from,valid_until) VALUES `

// TestPEREmploymentStoreTerm 试用转正式精确相接，同轴不得重叠且状态和修订均受约束。
func TestPEREmploymentStoreTerm(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perInsertTerm+`
	 (61,1,1,1,31,'STATUS','PROBATION','R1','2028-02-01','2028-02-16'),
	 (62,1,1,1,31,'STATUS','REGULAR','R1','2028-02-16','2028-03-01')`)
	// 同一雇佣的状态轴即使跨两个既有期间也不得重叠。
	expectState(t, db, perInsertTerm+`(63,1,1,1,31,'STATUS','REGULAR','R2','2028-02-15','2028-02-17')`, "23P01")
	// 职级轴与状态轴独立，可以覆盖相同期间。
	mustExec(t, db, perInsertTerm+`(64,1,1,1,31,'GRADE','G2','R2','2028-02-01','2028-03-01')`)
	expectState(t, db, perInsertTerm+`(65,1,1,1,31,'STATUS','PAY','R2','2028-02-16','2028-03-01')`, "23514")
	expectState(t, db, perInsertTerm+`(65,2,3,3,31,'STATUS','REGULAR','R3','2028-02-16','2028-03-01')`, "23503")
	checkTermPeriods(t, db)
}

// checkTermPeriods 回读三段有效属性及其原始半开期间。
func checkTermPeriods(t *testing.T, db *sql.DB) {
	t.Helper()
	const query = `SELECT count(*),count(*) FILTER (WHERE
	 (id=61 AND axis='STATUS' AND value_key='PROBATION' AND valid_from='2028-02-01' AND valid_until='2028-02-16') OR
	 (id=62 AND axis='STATUS' AND value_key='REGULAR' AND valid_from='2028-02-16' AND valid_until='2028-03-01') OR
	 (id=64 AND axis='GRADE' AND value_key='G2' AND valid_from='2028-02-01' AND valid_until='2028-03-01'))
	 FROM hcm_per_term WHERE tenant_id=1 AND employment_id=31 AND replaced_by IS NULL`
	var total, preserved int
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&total, &preserved))
	// 失败写入不得留下记录或改变已提交期间。
	if total != 3 || preserved != 3 {
		t.Fatalf("有效任职属性总数=%d，原始期间数=%d，均期望 3", total, preserved)
	}
}
