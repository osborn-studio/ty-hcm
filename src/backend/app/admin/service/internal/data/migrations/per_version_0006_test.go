// 从签发片回查受雇期间和工作主号，拒绝跨期与跨账套替换。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// TestPER0006VersionGuard 同一工作和同一公司主号分别排他，别号不受主号排他影响。
func TestPER0006VersionGuard(t *testing.T) {
	db := periodTrialDB6(t)
	checkOK(t, execPER0004(t, db, per0006HistoryOwnerInsert, 1, "C1", "P2", 1, per0006HistoryOwnerFixture))
	checkOK(t, execPER0004(t, db, per0006HistoryUseInsert, 1, "C1", 11, 1, 1, per0006HistoryUseFixture))
	const change = `UPDATE hcm_per_staff_use SET role=$1,employment_id=$2 WHERE id=$3`
	requirePER0004SQLState(t, execPER0004(t, db, change, "WORK", 31, 153), "23P01")
	requirePER0004SQLState(t, execPER0004(t, db, change, "COMPANY", nil, 153), "23P01")
	requirePER0004SQLState(t, execPER0004(t, db, change, "WORK", nil, 153), "23514")
	// 同一根的其他雇主可另行雇佣，不能重开同雇主相交的工作。
	const duplicate = perInsertEmployment + `(88,1,1,1,'other',11,'C1','LABOR','R88',1,$1,$2)`
	requirePER0004SQLState(t, execPER0004(t, db, duplicate, "2028-02-02", "2028-02-03"), "23P01")
	verifySlice6(t, db)
	verifyPost6(t, db)
}

// verifySlice6 只接受同一企业的工作主号及待遇，签发后旧证明不可改写。
func verifySlice6(t *testing.T, db *sql.DB) {
	seedHistoricFiles5(t, db)
	per0006SeedPolicies(t, db)
	digest := strings.Repeat("d", 64)
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 71, "proof-71", "sealed-71", digest))
	checkOK(t, execPER0004(t, db, per0006PayWrite, 91, 1, 71, "2028-02-01", nil))
	const q = per0006HistoryProofInsert
	requirePER0004SQLState(t, execPER0004(t, db, q, 1, 2, 78, 91, 151, 2, `{"segment":41}`, digest), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, q, 1, 1, 78, 91, 152, 1, `{"segment":41}`, digest), "23514")
	checkOK(t, execPER0004(t, db, q, 1, 1, 78, 91, 151, 1, `{"segment":41}`, digest))
	requirePER0004SQLState(t, execPER0004(t, db, `DELETE FROM hcm_per_slice_proof WHERE slice_id=$1`, 78), "23514")
}

// verifyPost6 核准组织、岗位、额度各自有独立的反查和期间保护。
func verifyPost6(t *testing.T, db *sql.DB) {
	const position = `INSERT INTO sys_positions(id,tenant_id,name,code,org_unit_id) VALUES(11,1,$1,$2,11)`
	checkOK(t, execPER0004(t, db, position, "岗位甲", "P11"))
	const q = `INSERT INTO hcm_per_post_version
 (id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,department_id,position_key,
 position_id,location_key,quota_key,valid_from,valid_until)
 SELECT $1,1,81,'C1','C1',1,11,id,11,$2,11,'W11',$3,'2028-01-01','2028-02-01'
 FROM hcm_org_version WHERE tenant_id=1 AND org_id=11 AND valid_from='2028-01-01'`
	checkOK(t, execPER0004(t, db, q, 101, "P11", "Q1"))
	requirePER0004SQLState(t, execPER0004(t, db, q, 102, "P11", "Q2"), "23P01")
	requirePER0004SQLState(t, execPER0004(t, db, q, 103, "P12", "Q1"), "23P01")
	const wrong = `UPDATE hcm_per_post_version SET org_id=$1 WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, wrong, 12, 101), "23503")
}
