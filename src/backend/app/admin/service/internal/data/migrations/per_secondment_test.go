// 支援关系只从本雇佣的实际派出段继承，兼职和支援不可超出雇佣。
package migrations

import (
	"database/sql"
	"testing"
)

// perSupportDB 建立两家企业三名员工，支援从第一位员工的首段派出。
func perSupportDB(t *testing.T) *sql.DB {
	t.Helper()
	db := perTimeline(t)
	mustExec(t, db, "BEGIN;"+perInsertEmployment+`
    (32,1,2,2,'E2',12,'C1','LABOR','R2',2,'2028-02-01','2028-03-01'),
    (33,2,3,3,'E3',21,'C1','LABOR','R1',3,'2028-02-01','2028-03-01');`+perInsertSegment+`
    (43,1,2,2,'S3',32,'PRIMARY',11,'W11','Asia/Shanghai','P11','A','1','Q1','O1','G1','C1','CNY','R2','2028-02-01','2028-03-01'),
    (44,2,3,3,'S4',33,'PRIMARY',21,'W21','Asia/Shanghai','P21','A','1','Q1','O1','G1','C1','CNY','R3','2028-02-01','2028-03-01');COMMIT;`)
	mustExec(t, db, `INSERT INTO hcm_per_segment
    (id,tenant_id,origin_book_id,revision_id,segment_no,employment_id,kind,parent_id,org_id,
    worksite_key,site_zone,position_key,share_key,fte,quota_key,occupancy_key,
    pay_group,payor_key,currency,proof_ref,valid_from,valid_until) VALUES
    (45,1,1,1,'S5',31,'SECONDMENT',41,12,'W12','Asia/Shanghai','P12','A','1.0','Q1','O1','G1','C1','CNY','R1','2028-02-10','2028-02-16')`)
	return db
}

// TestPEREmploymentStoreSupport 只有支援指向派出段，引用和份额都受同雇佣与日期约束。
func TestPEREmploymentStoreSupport(t *testing.T) {
	db := perSupportDB(t)
	const prefix = "UPDATE hcm_per_segment SET "
	// 同企业其他人、外企业、有效期不符、自指、未指定及错误段种类均不可用。
	expectState(t, db, prefix+"parent_id=43 WHERE id=45", "23503")
	expectState(t, db, prefix+"parent_id=44 WHERE id=45", "23503")
	for _, change := range []string{"parent_id=42", "parent_id=45", "parent_id=NULL", "kind='PART_TIME'",
		"valid_until=NULL", "valid_until='2028-02-17'", "fte='0.5'", "share_key='B'", "currency='USD'",
		"payor_key='C2'", "pay_group='G2'"} {
		expectState(t, db, prefix+change+" WHERE id=45", "23514")
	}
	// 从父段一侧修改也要检查现存支援。
	expectState(t, db, prefix+"share_key='B' WHERE id=41", "23514")
	expectState(t, db, prefix+"parent_id=41 WHERE id=42", "23514")
	expectState(t, db, prefix+"kind='PART_TIME',parent_id=NULL,valid_from='2028-01-30' WHERE id=45", "23514")
	checkTimelineRows(t, db)
}
