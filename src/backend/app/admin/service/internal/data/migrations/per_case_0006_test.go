// 旧规则、任职和名额按原写法入库，扩展行为不得改变原有生效含义。
package migrations

import (
	"database/sql"
	"testing"
)

// seedPeriod6 在旧库及新库复用同一条已持有名额及其原法人规则。
func seedPeriod6(t *testing.T, db *sql.DB) {
	t.Helper()
	seedPERSeries(t, db)
	mustExec(t, db, perInsertBasis+perOriginalBasis)
	seat := perSeatClaim{id: 91, segmentNo: "held-six", occupancyKey: "occupy-six", shareKey: "share-six"}
	checkOK(t, execPER0004(t, db, perInsertSeat, perSeatArgs(seat)...))
}

// TestPER0006LegacyPeriod 原规则不自动变成已核，原始依据、预占和任职保持旧口径。
func TestPER0006LegacyPeriod(t *testing.T) {
	db := perTimeline(t)
	seedPeriod6(t, db)
	checkPeriod6(t, db)
}

// checkPeriod6 一次读取旧业务链，连同各项可空增量及反查起点一起核对。
func checkPeriod6(t *testing.T, db *sql.DB) {
	t.Helper()
	const q = `SELECT p.version=1 AND p.state='LEGACY' AND p.revision_no=1 AND c.next_value=7
 AND num_nonnulls(p.closed_by,p.maker_binding_id,p.checker_binding_id,p.decision_at,p.voided_at)=0
 AND s.slice_no=1 AND s.superseded_by IS NULL AND s.state='HELD'
 AND e.hired_on IS NULL AND b.proof_schema='LEGACY' AND b.source_version=1
 AND NOT g.seat_exempt AND num_nonnulls(g.department_id,g.supervisor_id,g.exempt_ref)=0
 FROM hcm_per_policy p JOIN hcm_per_counter c ON c.policy_id=p.id AND c.tenant_id=p.tenant_id
 JOIN hcm_per_seat s ON s.tenant_id=p.tenant_id JOIN hcm_per_basis b ON b.tenant_id=s.tenant_id
 JOIN hcm_per_segment g ON g.id=b.segment_id JOIN hcm_per_employment e ON e.id=g.employment_id
 WHERE p.id=$1 AND s.id=$2 AND b.id=$3`
	// 旧值和兼容默认值必须同时成立。
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), q, 81, 91, 51).Scan(&ok))
	// 不接受只验证列存在却丢失历史值。
	if !ok {
		t.Fatal("旧政策、任职依据或名额默认值变化")
	}
}
