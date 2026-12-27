// 0032 的逐片计算不作改动，切换前只按真实岗位和编制的现行证据核对整段。
package migrations

import (
	"database/sql"
	"testing"
)

// openWork8 单份无固定止日的雇佣，自 2 月起沿用同一岗位和核定单位。
func openWork8(t *testing.T) *sql.DB {
	t.Helper()
	db := perPeople(t)
	mustExec(t, db, "BEGIN;"+perInsertEmployment+`
 (31,1,1,1,'E1',11,'C1','LABOR','R1',1,'2028-02-01',NULL);`+perInsertSegment+`
 (41,1,1,1,'S1',31,'PRIMARY',11,'W11','Asia/Shanghai','P11','A','1','Q1','O1','G1','C1','CNY','R1','2028-02-01',NULL);
 COMMIT;`)
	readyWork8(t, db)
	// 本例只使用第一岗，容量、工号与在用岗位均无上界。
	mustExec(t, db, `UPDATE hcm_per_staff_use SET valid_until=NULL WHERE id=201;
 UPDATE hcm_per_post_version SET replaced_by=81 WHERE id=2;
 UPDATE hcm_per_capacity SET superseded_by=81 WHERE id=82;
 UPDATE hcm_per_post_version SET valid_until=NULL WHERE id=1`)
	mustExec(t, db, perSeatRow+`(72,1,1,1,'S1','Q1','1','O1','A','1','USED',41,'2028-02-01',NULL)`)
	return db
}

// splitCapacity8 旧版收口与新版生效在同一业务日。
const splitCapacity8 = `UPDATE hcm_per_capacity SET valid_until='2028-07-01' WHERE id=81;
 INSERT INTO hcm_per_capacity(id,tenant_id,company_key,org_id,position_key,quota_key,limit_count,policy_id,valid_from)
 VALUES (83,1,'C1',11,'P11','Q1',1,81,'2028-07-01')`

// splitPost8 岗位和额度不变，按实际交界日收旧开新。
const splitPost8 = `UPDATE hcm_per_post_version SET valid_until='2028-07-01' WHERE id=1;
 INSERT INTO hcm_per_post_version (id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,
 department_id,position_key,position_id,location_key,quota_key,valid_from)
 VALUES (3,1,81,'C1','C1',1,11,11,11,'P11',11,'W11','Q1','2028-07-01')`

// TestPER0008AdjacentVersions 先只改容量再改岗位，接续无限尾有效，少一天、重叠及不足额仍拦截。
func TestPER0008AdjacentVersions(t *testing.T) {
	db := openWork8(t)
	checkCutover8(t, db, nil)
	mustExec(t, db, splitCapacity8)
	checkCutover8(t, db, nil)
	mustExec(t, db, splitPost8)
	checkCutover8(t, db, nil)
	// 换版不能掩盖同一日的两个现行版本。
	mustExec(t, db, `UPDATE hcm_per_post_version SET valid_from='2028-06-30' WHERE id=3;
 UPDATE hcm_per_capacity SET valid_from='2028-06-30' WHERE id=83`)
	checkCutover8(t, db, map[string]int64{"POST": 1, "CAPACITY": 1})
	checkBrokenVersions8(t, db)
}

// checkBrokenVersions8 分别核对真实断档、无界尾未覆盖和新片实占超额。
func checkBrokenVersions8(t *testing.T, db *sql.DB) {
	t.Helper()
	gap := map[string]int64{"POST": 1, "CAPACITY": 1, "SEAT": 1}
	mustExec(t, db, `UPDATE hcm_per_post_version SET valid_from='2028-07-02' WHERE id=3;
 UPDATE hcm_per_capacity SET valid_from='2028-07-02' WHERE id=83`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_post_version SET valid_from='2028-07-01',valid_until='2029-01-01' WHERE id=3;
 UPDATE hcm_per_capacity SET valid_from='2028-07-01',valid_until='2029-01-01' WHERE id=83`)
	checkCutover8(t, db, gap)
	// 覆盖存在也不能忽略容量变小。
	mustExec(t, db, `UPDATE hcm_per_post_version SET valid_until=NULL WHERE id=3;
 UPDATE hcm_per_capacity SET valid_until=NULL,limit_count=0 WHERE id=83`)
	checkCutover8(t, db, map[string]int64{"SEAT": 1})
}
