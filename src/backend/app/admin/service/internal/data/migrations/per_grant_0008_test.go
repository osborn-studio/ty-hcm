// 一项授权可同时由两份雇佣支撑，核准时刻不得为规避唯一键而错开。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0008GrantSources 同一角色、同一时刻、同一绑定的两个工作来源分别核对。
func TestPER0008GrantSources(t *testing.T) {
	db := perAccessDB(t)
	readyWork8(t, db)
	seedOtherProofs8(t, db)
	mustExec(t, db, `UPDATE hcm_person_binding SET person_key='P1' WHERE id=1`)
	seedConcurrentWork8(t, db)
	mustExec(t, db, perAccessRow+`(81,1,1,31,'ASSIGNMENT',1,1,'ref-31'),(82,1,1,32,'ASSIGNMENT',1,1,'ref-32')`)
	const at = "2028-02-01 00:00:00+00"
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 91, "WORK", 1, "ASSIGNMENT", 1, 81, "ref-31", at, "WORK"))
	// 原键会撞唯一索引。保留原记录，以第二份真实工作稳定编号区分来源。
	err := execPER0004(t, db, per0007GrantWrite, 92, "WORK", 1, "ASSIGNMENT", 1, 82, "ref-32", at, "WORK")
	requirePER0004SQLState(t, err, "23505")
	checkCutover8(t, db, map[string]int64{"ACCESS": 1})
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 92, "WORK", 1, "ASSIGNMENT.32", 1, 82, "ref-32", at, "WORK"))
	checkCutover8(t, db, nil)
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET source_key='ASSIGNMENT.31' WHERE id=91`)
	checkCutover8(t, db, nil)
	checkWrongGrant8(t, db)
}

// checkWrongGrant8 不接受另一份工作的来源、未知格式、空依据或非本人的绑定。
func checkWrongGrant8(t *testing.T, db *sql.DB) {
	t.Helper()
	gap := map[string]int64{"ACCESS": 1}
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET source_key='ASSIGNMENT' WHERE id=91;
 UPDATE hcm_per_grant_basis SET source_key='ASSIGNMENT.31' WHERE id=92`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET source_key='other' WHERE id=92`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET source_key='ASSIGNMENT.32',binding_id=2 WHERE id=92`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET binding_id=1,proof_ref='' WHERE id=92`)
	checkCutover8(t, db, gap)
}

// seedConcurrentWork8 同人同企业在第二家公司同时任职，另一岗位、额度与工号分别核清。
func seedConcurrentWork8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, "BEGIN;"+perInsertEmployment+`
 (32,1,1,1,'E2',11,'C2','LABOR','R2',2,'2028-02-01','2028-03-01');`+perInsertSegment+`
 (43,1,1,1,'S3',32,'PRIMARY',12,'W12','Asia/Shanghai','P22','A','1','Q2','O2','G1','C2','CNY','R2','2028-02-01','2028-03-01');
 COMMIT;`)
	// 两家公司各有一份公司主号，工作主号不借用第一份雇佣。
	mustExec(t, db, `INSERT INTO hcm_per_staff_owner(id,tenant_id,company_key,staff_no,subject_key,proof_key,revision_id)
 VALUES(102,1,'C2','0008','P1','proof',1);
 INSERT INTO hcm_per_staff_use(tenant_id,company_key,person_id,employment_id,owner_id,role,valid_from,valid_until,origin_book_id,revision_id)
 VALUES (1,'C2',11,32,102,'WORK','2028-02-01','2028-03-01',1,1),(1,'C2',11,NULL,102,'COMPANY','2028-02-01',NULL,1,1);
 INSERT INTO hcm_per_post_version(id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,
 department_id,position_key,position_id,location_key,quota_key,valid_from)
 VALUES(3,1,81,'C2','C2',1,12,12,12,'P22',22,'W12','Q2','2028-02-01');
 INSERT INTO hcm_per_capacity(tenant_id,company_key,org_id,position_key,quota_key,limit_count,policy_id,valid_from)
 VALUES(1,'C2',12,'P22','Q2',1,81,'2028-02-01')`)
}
