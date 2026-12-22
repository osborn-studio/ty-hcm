// 同企业其他获批单据不能替代指定号码的核验明细。
package migrations

import "testing"

// TestPERPersonStoreCorrection 未列入核验明细的号码不得解除排他。
func TestPERPersonStoreCorrection(t *testing.T) {
	db := perPeople(t)
	// 旧来源和已批准的另一账套修订先独立存在。
	mustExec(t, db, perInsertID+`(6,1,1,1,11,'STAFF','C1','manual','0007','E','2028-01-01',NULL)`)
	mustExec(t, db, `INSERT INTO hcm_flow_rule
        (id,tenant_id,book_id,rule_key,revision_no,company_key,business_code,form_key,scope_spec,nodes,published_by,valid_from,valid_until)
        VALUES (10,1,2,'review',1,'two','PER','entry','{}','[{}]',1,'2028-01-01','2029-01-01');
        UPDATE hcm_revision SET approval_state='APPROVED',submitted_at='2028-02-01',snapshot='{}',flow_rule_id=10,
        submitter_binding_id=1,accept_no='R-2' WHERE id=2`)
	expectState(t, db, "UPDATE hcm_per_identifier SET replaced_by=2 WHERE id=6", "23514")
	// 只批准号码 6 的归属更正。原行保留，新的生效归属可以使用原号。
	mustExec(t, db, `INSERT INTO hcm_per_resolution
        (tenant_id,book_id,revision_id,ordinal,kind,target_type,target_key,old_person_id,new_person_id,before_ref,after_ref,proof_ref)
        VALUES (1,2,2,1,'OWNER','IDENTIFIER','6',11,12,'A','B','approved');
        UPDATE hcm_per_identifier SET replaced_by=2 WHERE id=6`)
	mustExec(t, db, perInsertID+`(7,1,2,2,12,'STAFF','C1','import','0007','F','2028-01-01',NULL)`)
	expectState(t, db, "UPDATE hcm_per_identifier SET replaced_by=NULL WHERE id=6", "23514")
}
