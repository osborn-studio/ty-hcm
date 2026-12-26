// 已同意的旧修订必须同时保留经办和批准，两者不能由接手记录代替。
package migrations

import "testing"

// TestPER0008ApprovalRoles 验证相同修订的参与链和原单根，不按参与总数放行。
func TestPER0008ApprovalRoles(t *testing.T) {
	db := perAccessDB(t)
	seedWorkChain8(t, db)
	mustExec(t, db, workApprove8)
	const row = `INSERT INTO hcm_per_involvement(tenant_id,book_id,case_id,revision_id,root_case_id,role_code,
 member_id,binding_id,actor_key,command_id,role_binding_id,role_member_id,role_person_key,owner_epoch,basis_digest)
 VALUES(1,2,2,2,2,$1,$2,$2,$3,$4,$2,$2,$3,1,repeat('d',64))`
	checkOK(t, execPER0004(t, db, row, "TAKEOVER", 1, "handler", 1))
	requireWorkGaps8(t, db, 1, map[string]int64{"PARTICIPANT": 1})
	// 同一人的批准也无法构成独立参与证据。
	checkOK(t, execPER0004(t, db, row, "HANDLER", 1, "handler", 2))
	checkOK(t, execPER0004(t, db, row, "APPROVER", 1, "handler", 3))
	requireWorkGaps8(t, db, 1, map[string]int64{"PARTICIPANT": 1})
	checkOK(t, execPER0004(t, db, `DELETE FROM hcm_per_involvement WHERE tenant_id=$1 AND command_id=$2`, 1, 3))
	checkOK(t, execPER0004(t, db, row, "APPROVER", 2, "approver", 4))
	requireWorkGaps8(t, db, 1, nil)
}
