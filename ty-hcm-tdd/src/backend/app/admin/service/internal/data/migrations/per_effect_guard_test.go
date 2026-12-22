// 只有确认过的原业务来源才可采用，改写或释放已采用行会破坏结果回查。
package migrations

import "testing"

// TestPEREffectStoreRequestBook 人事请求必须选账，原平台请求仍可无账套。
func TestPEREffectStoreRequestBook(t *testing.T) {
	db := perRevisionDB(t)
	expectState(t, db, perCommandInsert+"(1,1,NULL,'U','PER_ENTRY','A'"+perRequestTail, "23514")
	mustExec(t, db, perCommandInsert+"(2,1,NULL,'U','ORG_EDIT','B'"+perRequestTail)
}

// TestPEREffectStoreGuard 不可在无成功指令时改成已采用，亦不可篡改在办来源。
func TestPEREffectStoreGuard(t *testing.T) {
	db := perEffectDB(t)
	expectState(t, db, "UPDATE hcm_per_claim SET state='APPLIED',closed_at=now(),version=2 WHERE id=1", "23514")
	expectState(t, db, "UPDATE hcm_per_claim SET source_version='v2',version=2 WHERE id=1", "23514")
	expectState(t, db, "DELETE FROM hcm_per_claim WHERE id=1", "23514")
	expectState(t, db, perEffectRow+perEffectOne, "23514")
	// 成功采用后，只可回读，不能再次开放或覆盖凭据。
	mustExec(t, db, "BEGIN;"+perEffectRow+perEffectOne+";"+perApplyOne+"COMMIT;")
	expectState(t, db, "UPDATE hcm_per_claim SET state='OPEN',closed_at=NULL,version=3 WHERE id=1", "23514")
	expectState(t, db, "UPDATE hcm_per_effect SET result_ref='rewrite' WHERE id=11", "23514")
	expectState(t, db, "DELETE FROM hcm_per_effect WHERE id=11", "23514")
	expectState(t, db, "UPDATE hcm_execution SET revision_id=2 WHERE id=1", "23503")
}

// TestPEREffectStorePartial 两行来源只登记其一时，连同指令回执在提交边界回滚。
func TestPEREffectStorePartial(t *testing.T) {
	db := perEffectDB(t)
	mustExec(t, db, perClaimInsert+`(2,1,1,1,'IMPORT','ENTRY','R2','v1',repeat('b',64),'OPEN')`)
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), perEffectRow+perEffectOne+";"+perApplyOne)
	checkOK(t, err)
	expectCommitState(t, tx, "23514")
	var open, applied, receipts int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
  (SELECT count(*) FROM hcm_per_claim WHERE state='OPEN' AND revision_id=1),
  (SELECT count(*) FROM hcm_per_effect),
  (SELECT count(*) FROM hcm_execution WHERE receipt_key IS NOT NULL)`).Scan(&open, &applied, &receipts))
	// 所有来源仍在办，无事实、无回执。
	if open != 2 || applied != 0 || receipts != 0 {
		t.Fatalf("回滚后在办 %d，事实 %d，回执 %d", open, applied, receipts)
	}
}

// TestPEREffectStoreGroup 指令不得脱离来源单独确认，正常两行可共享原指令。
func TestPEREffectStoreGroup(t *testing.T) {
	db := perEffectDB(t)
	mustExec(t, db, perClaimInsert+`(2,1,1,1,'IMPORT','ENTRY','R2','v1',repeat('b',64),'OPEN')`)
	expectState(t, db, "UPDATE hcm_execution SET state='APPLIED',finished_at=now(),receipt_key='ACK1',result_ref='RESULT1' WHERE id=1", "23514")
	// 两个实际来源、同一个交接结果，一次提交。
	mustExec(t, db, "BEGIN;"+perEffectRow+perEffectOne+
		`,(12,1,1,1,1,'IMPORT','ENTRY','R2','v1',repeat('b',64),'RESULT1',now());`+perApplyOne+
		`UPDATE hcm_per_claim SET state='APPLIED',closed_at=now(),version=2 WHERE id=2;COMMIT;`)
	var effects, commands int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*),count(DISTINCT execution_id)
 FROM hcm_per_effect WHERE revision_id=1 AND result_ref='RESULT1'`).Scan(&effects, &commands))
	// 所有行均已落账，指令数保持 1。
	if effects != 2 || commands != 1 {
		t.Fatalf("期望两行一次，实际 %d 行 %d 次", effects, commands)
	}
}
