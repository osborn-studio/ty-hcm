// 从引用关系另一端修改原单、任务或审批，提交时仍须核对最后的占用和分派。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0009ManifestLast 先独立提交合法预占，再试图提交一份未包含该占用的替代清单。
func TestPER0009ManifestLast(t *testing.T) {
	db := perRevisionDB(t)
	perApproveBasis(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	checkOK(t, execPER0004(t, db, perInsertSeat, 75, 1, 1, 1, "S3", "Q1", "U2", "O3", "A", "1", "HELD", "2028-02-15", "2028-02-16"))
	// 不能只在插入占用时检查尚未写入的快照。
	const submit = `UPDATE hcm_revision SET submitted_at=now(),approval_state='APPROVED',
 snapshot=jsonb_build_object('seatReplacements',$1::jsonb),flow_rule_id=10,submitter_binding_id=1,accept_no='R-1'
 WHERE id=$2`
	tx := seatTx9(t, db)
	seatWrite9(t, tx, submit, seatPlan9, 1)
	expectCommitState(t, tx, "23514")
	checkOK(t, Apply(t.Context(), db))
}

// pooledTask9 是未指定办理人的开放人事任务。
const pooledTask9 = `INSERT INTO hcm_task(id,tenant_id,book_id,revision_id,step_no,node_code,state,resolution,pool_mode)
 VALUES($1,1,1,1,1,'hr','OPEN','{}',true)`

// poolMember9 为目标任务写入一条当代或故意错代的分派。
func poolMember9(t *testing.T, db *sql.DB, generation, binding int) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0004PoolWrite, 1, 1, 44, nil, generation, 1, binding, "hr", nil, "self", seatDigest9))
}

// TestPER0009PoolReverse 业务类型、代次与成员变化均不能绕过分派侧的检查。
func TestPER0009PoolReverse(t *testing.T) {
	db := perRevisionDB(t)
	seed0004Memberships(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	checkOK(t, execPER0004(t, db, pooledTask9, 44))
	poolMember9(t, db, 1, 1)
	// 既有非池任务必须继续符合原指定规则，旧代记录关闭后允许保留。
	t.Run("开放池错代", func(t *testing.T) {
		policyCheck9{t, db}.expectState(`UPDATE hcm_task SET generation=$1 WHERE id=$2`, "23503", 2, 44)
	})
	t.Run("成员换绑", func(t *testing.T) {
		checkOK(t, execPER0004(t, db, `INSERT INTO sys_users(id,tenant_id,username) VALUES($1,1,'other')`, 3))
		policyCheck9{t, db}.expectState(`UPDATE sys_memberships SET user_id=$1 WHERE id=$2`, "23503", 3, 1)
	})
	t.Run("原单改类", func(t *testing.T) {
		policyCheck9{t, db}.expectState(`UPDATE hcm_case SET business_code=$1 WHERE id=$2`, "23514", "UPDATE", 1)
	})
}

// TestPER0009PoolStock 旧指定待办即使存在同代分派也不是任务池，成员还须对应原绑定。
func TestPER0009PoolStock(t *testing.T) {
	db := perRevisionDB(t)
	seed0004Memberships(t, db)
	const task = `INSERT INTO hcm_task(id,tenant_id,book_id,revision_id,step_no,node_code,state,resolution,
 principal_member_id,assignee_member_id,assignee_binding_id) VALUES($1,1,1,1,1,'hr','OPEN','{}',1,2,2)`
	checkOK(t, execPER0004(t, db, task, 44))
	poolMember9(t, db, 1, 1)
	checkGuardRollback9(t, db, "23503", "ck_per_active_pool")
}

// TestPER0009ActorStock 成员和绑定各自存在，但属于不同账号。
func TestPER0009ActorStock(t *testing.T) {
	db := perRevisionDB(t)
	seed0004Memberships(t, db)
	mustExec(t, db, docket0004Insert)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_docket SET owner_member=$1 WHERE case_id=$2`, 2, 1))
	checkGuardRollback9(t, db, "23503", "ck_per_actor_identity")
}

// TestPER0009MaterialStock 明确属于另一人的密封资料即使外键齐全也要隔离。
func TestPER0009MaterialStock(t *testing.T) {
	db := perAuditDB(t)
	seedPurposes5(t, db)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_profile SET secret_id=$1 WHERE id=$2`, 4, 1))
	checkGuardRollback9(t, db, "23503", "ck_per_material_owner")
}

// TestPER0009PriorAction 前一版即使自己仍指向合法明细，也不能让下一版失去依据。
func TestPER0009PriorAction(t *testing.T) {
	db := perAuditDB(t)
	seed0004Memberships(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	checkOK(t, execPER0004(t, db, followup7, workItem7(71, 1, nil, nil)...))
	next := workItem7(72, 2, 71, nil)
	next[12] = "note"
	tx := seatTx9(t, db)
	seatWrite9(t, tx, closeAction7, 71)
	seatWrite9(t, tx, followup7, next...)
	checkOK(t, tx.Commit())
	policyCheck9{t, db}.expectState(`UPDATE hcm_per_followup SET subject_key=$1 WHERE id=$2`, "23514", "other", 71)
	policyCheck9{t, db}.expectState(`DELETE FROM hcm_per_followup WHERE id=$1`, "23514", 72)
}
