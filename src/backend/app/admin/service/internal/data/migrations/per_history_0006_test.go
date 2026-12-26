// 两个主岗和期间内的支援共同保留当期核准版本。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// TestPER0006HistoryLinks 从原签发片反查工作主号、任职与支援父段和跨期岗位。
func TestPER0006HistoryLinks(t *testing.T) {
	db := perSupportDB(t)
	seedPERAudit(t, db)
	seedPERBatches(t, db)
	seedHistoricFiles5(t, db)
	checkOK(t, execPER0004(t, db, perInsertTerm+`(61,1,1,1,31,'STATUS','PROBATION',$1,'2028-02-01','2028-02-16')`, "phase"))
	seedPost6(t, db)
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_per_staff_use
 (id,tenant_id,company_key,person_id,employment_id,owner_id,role,valid_from,valid_until,origin_book_id,revision_id)
 VALUES(15,1,$1,11,31,17,$2,'2028-02-01','2028-03-01',1,1)`, "C1", "WORK"))
	// 只登记依据和受控引用，不写金额。
	const proof = `INSERT INTO hcm_per_slice_proof(tenant_id,book_id,slice_id,pay_id,use_id,revision_id,source_rows,basis_digest)
 VALUES(1,1,78,18,15,1,$1,$2)`
	checkOK(t, execPER0004(t, db, proof, `{"segment":41}`, strings.Repeat("c", 64)))
	requirePER0004SQLState(t, execPER0004(t, db, proof, `{"segment":42}`, strings.Repeat("b", 64)), "23505")
	checkLinks6(t, db)
}

// seedPost6 两个岗位的使用期间恰好衔接。
func seedPost6(t *testing.T, db *sql.DB) {
	const q = `INSERT INTO hcm_per_post_version
 (id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,department_id,position_key,
 position_id,location_key,quota_key,valid_from,valid_until) VALUES
 (1,1,81,$1,$1,1,11,11,11,'P11',11,'W11','Q1','2028-02-01','2028-02-16'),
 (2,1,81,$1,$1,1,12,12,12,'P12',12,'W12','Q1','2028-02-16','2028-03-01')`
	checkOK(t, execPER0004(t, db, q, "C1"))
}

// checkLinks6 以签发片的原段为起点，同时回查原依据及下一段。
func checkLinks6(t *testing.T, db *sql.DB) {
	const q = `SELECT count(*)=2 AND min(p.id)=1 AND max(p.id)=2 AND bool_and(t.planned_until IS NULL)
 FROM hcm_per_slice_proof r JOIN hcm_per_slice s ON s.id=r.slice_id AND s.book_id=r.book_id
 JOIN hcm_per_staff_use u ON u.id=r.use_id AND u.role='WORK' AND u.owner_id=17
 JOIN hcm_per_segment a ON a.id=s.segment_id AND a.employment_id=u.employment_id
 JOIN hcm_per_segment b ON b.parent_id=a.id AND b.kind='SECONDMENT'
 JOIN hcm_per_term t ON t.employment_id=a.employment_id AND t.axis='STATUS'
 JOIN hcm_per_basis h ON h.segment_id=a.id AND h.id=51 AND h.source_version=1
 JOIN hcm_per_segment g ON g.employment_id=a.employment_id AND g.kind='PRIMARY'
 JOIN hcm_per_post_version p ON p.tenant_id=g.tenant_id AND p.position_key=g.position_key
 AND p.valid_from=g.valid_from AND p.valid_until=g.valid_until
 WHERE r.slice_id=$1 AND r.source_rows->>'segment'='41' AND b.id=45 AND r.pay_id=18`
	// 不用跨期新版本替代原依据。
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), q, 78).Scan(&ok))
	// 两段都应指向原核准版本。
	if !ok {
		t.Fatal("原片或跨期归属不可反查")
	}
}
