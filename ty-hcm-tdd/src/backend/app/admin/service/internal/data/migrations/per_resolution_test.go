// 核准合并、拆分、号码与归属更正必须保留原单及前后证据。
package migrations

import "testing"

// TestPERPersonStoreResolution 原单项号防重，人员两端按企业复核。
func TestPERPersonStoreResolution(t *testing.T) {
	db := perPeople(t)
	const add = `INSERT INTO hcm_per_resolution
        (tenant_id,book_id,revision_id,ordinal,kind,target_type,target_key,old_person_id,new_person_id,before_ref,after_ref,proof_ref) VALUES `
	// 经办账套可以处理同企业人员，外企业人员、错账修订和无目标记录均拒绝。
	mustExec(t, db, add+`(1,1,1,1,'MERGE','IDENTIFIER','11',11,12,'a','b','approval')`)
	expectState(t, db, add+`(1,1,1,1,'SPLIT','BINDING','12',12,11,'a','b','approval')`, "23505")
	expectState(t, db, add+`(1,1,1,2,'NUMBER','IDENTIFIER','13',11,21,'a','b','approval')`, "23503")
	expectState(t, db, add+`(1,1,2,2,'NUMBER','IDENTIFIER','13',11,12,'a','b','approval')`, "23503")
	expectState(t, db, add+`(1,1,1,2,'OWNER','SEGMENT','13',NULL,NULL,'a','b','approval')`, "23514")
	expectState(t, db, add+`(1,1,1,2,'OWNER','UNKNOWN','13',11,12,'a','b','approval')`, "23514")
	// 留痕明细只允许追加。
	expectState(t, db, "UPDATE hcm_per_resolution SET proof_ref='new'", "23514")
	expectState(t, db, "DELETE FROM hcm_per_resolution", "23514")
}
