// 查验尝试不能套用另一修订的原执行，决定必须核对代次与复核身份。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0007CheckScope 查验按真实工作流记录，原执行与改期执行不能互换。
func TestPER0007CheckScope(t *testing.T) {
	db := perAccessDB(t)
	per0007SeedChain(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, materialReferences)
	mustExec(t, db, periodReferences)
	mustExec(t, db, actionReferences)
	seedProof7(t, db)
	// 只换执行号，修订、原单、报到和查验不变。
	const row = `INSERT INTO hcm_per_arrival_check(tenant_id,book_id,case_id,revision_id,arrival_id,inspection_id,
 try_key,change_revision_id,entry_exec_id,change_exec_id,edition,state,blocks,command_id)
 VALUES(1,1,1,1,51,52,$1,7,$2,$3,1,$4,$5,1)`
	checkOK(t, execPER0004(t, db, row, "try", 7, 8, "WAITING", "[]"))
	requirePER0004SQLState(t, execPER0004(t, db, row, "wrong", 8, 7, "WAITING", "[]"), "23503")
	checkDecision7(t, db)
}

// seedProof7 真实报到在先，次日亲验由同一企业另一身份记录。
func seedProof7(t *testing.T, db *sql.DB) {
	const report = `INSERT INTO hcm_per_arrival(id,tenant_id,book_id,case_id,revision_id,episode_key,fact_no,member_id,binding_id,
 actor_key,command_id,kind,actual_day,inspected_at,proof_ref,basis_digest,prior_id)
 VALUES (51,1,1,1,1,$1,1,11,1,$2,1,$3,$4,NULL,$5,$6,NULL),(52,1,1,1,1,$1,2,12,2,$7,3,$8,$4,$9,$5,$6,51)`
	checkOK(t, execPER0004(t, db, report, "episode", "actor", "REPORT", "2028-02-24", "proof", per0007Digest,
		"checker", "INSPECT", "2028-02-25T10:00:00+08:00"))
}

// checkDecision7 拒绝执行版本丢失、双人同人和经办代理冲突。
func checkDecision7(t *testing.T, db *sql.DB) {
	per0007WriteInstructions(t, db)
	const stmt = `INSERT INTO hcm_per_decision(tenant_id,book_id,revision_id,execution_id,kind,execution_version,
 instruction_generation,basis_digest,state,member_id,binding_id,actor_key,principal_key,command_id,
 check_member_id,check_binding_id,check_actor_key,check_command_id,decided_at)
 VALUES(1,1,1,7,$1,$2,2,$3,$4,11,1,$5,$6,1,12,2,$7,3,now())`
	per0004RequireCheckRejected(t, db, stmt, "CANCEL", nil, per0007Basis, "COMPLETED", "creator", nil, "checker")
	per0004RequireCheckRejected(t, db, stmt, "CANCEL", 1, per0007Basis, "COMPLETED", "creator", nil, "creator")
	per0004RequireCheckRejected(t, db, stmt, "CANCEL", 1, per0007Basis, "COMPLETED", "creator", "checker", "checker")
	checkOK(t, execPER0004(t, db, stmt, "CANCEL", 1, per0007Basis, "COMPLETED", "creator", nil, "checker"))
}
