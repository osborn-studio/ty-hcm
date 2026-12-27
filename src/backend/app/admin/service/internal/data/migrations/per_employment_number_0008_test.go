// 旧号不一定来自导入。同一根只核对公司主号会漏掉返聘后的工作，须从每份雇佣反查。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0008StaffByEmployment 公司主号和工作主号各自核对，实际标识存在时必须相符。
func TestPER0008StaffByEmployment(t *testing.T) {
	db := perTimeline(t)
	readyWork8(t, db)
	checkCutover8(t, db, nil)
	gap := map[string]int64{"STAFF_USE": 1}
	mustExec(t, db, `UPDATE hcm_per_staff_use SET role='ALIAS' WHERE id=201`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_staff_use SET role='WORK' WHERE id=201;
 UPDATE hcm_per_staff_use SET role='ALIAS' WHERE id=202`)
	checkCutover8(t, db, gap)
	// 不能借用同一人另一公司的同号标识。
	mustExec(t, db, perInsertID+`(82,1,1,1,11,'STAFF','C2','staff','0007','proof','2028-02-01',NULL)`)
	mustExec(t, db, `UPDATE hcm_per_staff_use SET role='COMPANY' WHERE id=202;
 UPDATE hcm_per_staff_use SET identifier_id=82 WHERE id=201`)
	staffGapCount8(t, db, "STAFF_USE", 1)
	staffGapCount8(t, db, "STAFF_OWNER", 1)
}

// TestPER0008StaffRehire 返聘只给首份工作建过主号时必须报缺，即使公司主号和首份工作都正常。
func TestPER0008StaffRehire(t *testing.T) {
	db := perTimeline(t)
	readyWork8(t, db)
	seedRehire8(t, db)
	gap := map[string]int64{"STAFF_USE": 1}
	checkCutover8(t, db, gap)
	// 相邻版本可共同覆盖，前后任一端多一天或少一天均不合法。
	mustExec(t, db, `INSERT INTO hcm_per_staff_use(id,tenant_id,company_key,person_id,employment_id,
 owner_id,identifier_id,role,valid_from,valid_until,origin_book_id,revision_id)
 VALUES (203,1,'C1',11,32,101,81,'WORK','2028-03-01','2028-03-16',1,1),
 (204,1,'C1',11,32,101,81,'WORK','2028-03-16','2028-04-01',1,1)`)
	checkCutover8(t, db, nil)
	mustExec(t, db, `UPDATE hcm_per_staff_use SET valid_until='2028-03-15' WHERE id=203`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_staff_use SET valid_until='2028-03-16' WHERE id=203;
 UPDATE hcm_per_staff_use SET valid_until=NULL WHERE id=204`)
	checkCutover8(t, db, gap)
}

// seedRehire8 同公司同人返聘，有独立的主岗和相接岗位版本。
func seedRehire8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, "BEGIN;"+perInsertEmployment+`
 (32,1,1,1,'E2',11,'C1','LABOR','R2',2,'2028-03-01','2028-04-01');`+perInsertSegment+`
 (43,1,1,1,'S3',32,'PRIMARY',12,'W12','Asia/Shanghai','P12','A','1','Q1','O2','G1','C1','CNY','R2','2028-03-01','2028-04-01');
 INSERT INTO hcm_per_post_version(id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,
 org_version_id,department_id,position_key,position_id,location_key,quota_key,valid_from)
 VALUES(3,1,81,'C1','C1',1,12,12,12,'P12',12,'W12','Q1','2028-03-01');COMMIT;`)
}
