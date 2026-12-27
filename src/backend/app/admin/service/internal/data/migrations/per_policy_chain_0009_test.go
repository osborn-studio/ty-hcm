// 核准、恢复和原版收口从两个方向核对同一有效序列。
package migrations

import (
	"database/sql"
	"testing"
)

// 一月的待核版本预先注明二月截止。
const firstGap9 = `INSERT INTO hcm_per_policy
 (tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,valid_until,state,maker_binding_id)
 VALUES(1,3,'NUMBER','gap',3,'{"width":6}','approval',$1,'2028-01-01','2028-02-01','REQUESTED',1)`

// policyGap9 三月的版本开放，两份政策之间留出一个月。
func policyGap9(t *testing.T, laterFirst bool) *sql.DB {
	t.Helper()
	db := orgDB(t)
	preparePER0009(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	later := perPolicy0009{id: 4, key: "gap", from: "2028-03-01", state: "REQUESTED"}
	// 同键只有一个待核名额，先完成首笔再提交另一笔。
	if laterFirst {
		insertPER0009(t, db, later)
		confirmPER0009(t, db, 4)
		checkOK(t, execPER0004(t, db, firstGap9, seatDigest9))
	} else {
		checkOK(t, execPER0004(t, db, firstGap9, seatDigest9))
		confirmPER0009(t, db, 3)
		insertPER0009(t, db, later)
	}
	return db
}

// TestPER0009PolicyGap 两版不重叠但相隔整月，两种顺序均不得核准第二笔。
func TestPER0009PolicyGap(t *testing.T) {
	t.Run("先一月", func(t *testing.T) {
		db := policyGap9(t, false)
		policyCheck9{t, db}.expectState(perConfirm0009, "23514", "CONFIRMED", 2, "2028-01-02", 1, 4, "REQUESTED")
	})
	t.Run("先三月", func(t *testing.T) {
		db := policyGap9(t, true)
		policyCheck9{t, db}.expectState(perConfirm0009, "23514", "CONFIRMED", 2, "2028-01-02", 1, 3, "REQUESTED")
	})
}

// TestPER0009PolicyGapRestore 在触发器启用前恢复两份双人核准事实，完整目录仍应隔离断档。
func TestPER0009PolicyGapRestore(t *testing.T) {
	db := policyGap9(t, true)
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-01-02", 1, 3, "REQUESTED")
	checkOK(t, tx.Commit())
	isolatedRestart9(t, db, "23514", "ck_per_policy_record")
	requireRollbackRows9(t, db, `SELECT count(*)=2 FROM hcm_per_policy WHERE state=$1`, "CONFIRMED")
}

// sameStart9 沿用二月起日，原来一月的收口仍要指向最初的二月版本。
func sameStart9(t *testing.T, db *sql.DB, id int64) {
	t.Helper()
	insertPER0009(t, db, perPolicy0009{id: id, key: "permanent", from: "2028-02-01", state: "REQUESTED"})
	replacePolicy9(t, db, id, true)
	const intact = `SELECT count(*)=1 FROM hcm_per_policy WHERE id=3 AND closed_by=4
 AND valid_until='2028-02-01' AND state='CONFIRMED' AND version=3 AND policy_key=$1`
	requireRollbackRows9(t, db, intact, "permanent")
	checkOK(t, Apply(t.Context(), db))
}

// TestPER0009PolicyReissue 收口不是采用。原指针不动，两次同日起换版后应可追溯并受控重启。
func TestPER0009PolicyReissue(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	replacePolicy9(t, db, 4, false)
	// 即使有既存前件也不能单独提交作废，更不能先作废已收口的原版。
	policyCheck9{t, db}.expectState(perVoid0009, "23514", "VOIDED", "2028-02-03", 1, 3)
	policyCheck9{t, db}.expectState(perVoid0009, "23514", "VOIDED", "2028-02-03", 1, 4)
	sameStart9(t, db, 5)
	sameStart9(t, db, 6)
	const read = `SELECT count(*)=2 FROM hcm_per_policy WHERE id IN (4,5) AND state=$1`
	requireRollbackRows9(t, db, read, "VOIDED")
	// 真正采用后，最后的核准版仍不得再作废。
	adoptPER0009(t, db, 6)
	policyCheck9{t, db}.expectState(perVoid0009, "23514", "VOIDED", "2028-02-03", 1, 6)
	checkOK(t, PreparePER(t.Context(), db, signGuard9(t, db), func() error { return errPERGate }))
}

// TestPER0009PolicyReissueRestore 单独验证仅恢复原收口和合法同日替代链即可重启。
func TestPER0009PolicyReissueRestore(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	replacePolicy9(t, db, 4, false)
	insertPER0009(t, db, perPolicy0009{id: 5, key: "permanent", from: "2028-02-01", state: "REQUESTED"})
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, perVoid0009, "VOIDED", "2028-02-03", 1, 4)
	seatWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-02-03", 1, 5, "REQUESTED")
	checkOK(t, tx.Commit())
	checkOK(t, PreparePER(t.Context(), db, signGuard9(t, db), func() error { return errPERGate }))
	// 不能直接跳到别日起的核准版本。
	tx = recoveryTx9(t, db)
	seatWrite9(t, tx, `UPDATE hcm_per_policy SET valid_from=$1 WHERE id=$2`, "2028-02-02", 5)
	checkOK(t, tx.Commit())
	isolatedRestart9(t, db, "23514", "ck_per_policy_record")
}

// TestPER0009PolicySameCommit 同一事务收口、核准和同日更正不得误判原后继必须仍有效。
func TestPER0009PolicySameCommit(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	tx := seatTx9(t, db)
	seatWrite9(t, tx, closePolicy9, "2028-02-01", 4, 1, 3)
	seatWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-02-03", 1, 4, "REQUESTED")
	// 从刚确认的版本另立一份内容相同的待核修订，再作废、核准。
	const request = `INSERT INTO hcm_per_policy
 (tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state,maker_binding_id)
 SELECT tenant_id,$1,kind,policy_key,revision_no+1,spec,approval_ref,digest,valid_from,'REQUESTED',maker_binding_id
 FROM hcm_per_policy WHERE id=$2`
	seatWrite9(t, tx, request, 5, 4)
	seatWrite9(t, tx, perVoid0009, "VOIDED", "2028-02-03", 1, 4)
	seatWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-02-03", 1, 5, "REQUESTED")
	checkOK(t, tx.Commit())
	checkOK(t, Apply(t.Context(), db))
}
