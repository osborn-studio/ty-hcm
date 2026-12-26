// 实际批准指令、授权来源和收权截止不能借用不相干的执行或账套。
package migrations

import "testing"

// TestPER0007ExecutionSource 先重放旧授权和原指令，再尝试重复引用改期或借用另一授权。
func TestPER0007ExecutionSource(t *testing.T) {
	db := perAccessDB(t)
	per0007SeedChain(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, materialReferences)
	mustExec(t, db, periodReferences)
	mustExec(t, db, actionReferences)
	per0007WriteInstructions(t, db)
	per0007WriteExit(t, db)
	per0007WriteGrants(t, db)
	// 仅命中历史同一执行代次的重复改期也要拦截。
	checkOK(t, execPER0004(t, db, per0007InstructionSeal, "2028-03-01 00:00:00+00", 72))
	requirePER0004SQLState(t, execPER0004(t, db, per0007InstructionWrite, 75, 7, 3, 8, "2028-03-02",
		"2028-03-02 09:00:00+00", per0007Digest, per0007Basis), "23505")
	per0004RequireCheckRejected(t, db, `UPDATE hcm_per_grant_basis SET access_link_id=NULL WHERE id=$1`, 91)
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_grant_basis SET grant_row_id=$1 WHERE id=$2`, 21, 91), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_exit_current SET approval_id=$1 WHERE id=$2`, 2, 102), "23503")
}
