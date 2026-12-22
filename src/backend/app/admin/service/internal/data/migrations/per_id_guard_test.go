// 号码归属的查重依据、可见历史和所属企业必须同时可信。
package migrations

import "testing"

// TestPERPersonStoreIDGuard 号码文本、核验凭证与所属修订必须对应。
func TestPERPersonStoreIDGuard(t *testing.T) {
	db := perPeople(t)
	// 错误来源不得因技术列容量较大而被放宽。
	expectState(t, db, perInsertID+`(1,1,1,1,11,'EXTERNAL','C1','x',repeat('人',65),'E','2028-01-01',NULL)`, "23514")
	expectState(t, db, perInsertID+`(2,1,1,1,11,'STAFF','C1','x','1.7E9','E','2028-01-01',NULL)`, "23514")
	expectState(t, db, perInsertID+`(3,1,1,1,11,'STAFF','C1','x','0007','  ','2028-01-01',NULL)`, "23514")
	expectState(t, db, perInsertID+`(4,1,1,1,21,'STAFF','C1','x','0007','E','2028-01-01',NULL)`, "23503")
	expectState(t, db, perInsertID+`(5,1,1,2,11,'STAFF','C1','x','0007','E','2028-01-01',NULL)`, "23503")
	// 独立来源可以各有一个同号；同一来源重叠则被禁止。
	mustExec(t, db, perInsertID+`(6,1,1,1,11,'EXTERNAL','C1','x','0007','E','2028-01-01',NULL),
        (7,1,2,2,12,'EXTERNAL','C1','y','0007','F','2028-01-01',NULL)`)
	expectState(t, db, perInsertID+`(8,1,2,2,12,'EXTERNAL','C1','x','0007','G','2028-02-01',NULL)`, "23P01")
	expectState(t, db, "UPDATE hcm_per_identifier SET person_id=12 WHERE id=6", "23514")
	expectState(t, db, "UPDATE hcm_per_identifier SET replaced_by=2 WHERE id=6", "23514")
	expectState(t, db, "DELETE FROM hcm_per_identifier WHERE id=6", "23514")
}
