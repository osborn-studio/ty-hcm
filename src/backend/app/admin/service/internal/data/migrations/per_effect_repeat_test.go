// 已采用过的来源只能按原结果回查，新版应从原单发起更正。
package migrations

import "testing"

// TestPEREffectStoreRepeat 已经采用的旧版本、无更正关系的新版本和混入旧来源的整组均被拒绝。
func TestPEREffectStoreRepeat(t *testing.T) {
	db := perEffectDB(t)
	mustExec(t, db, "BEGIN;"+perEffectRow+perEffectOne+";"+perApplyOne+"COMMIT;")
	const old = `(2,1,2,2,'IMPORT','ENTRY','R1','v1',repeat('a',64),'OPEN')`
	expectState(t, db, perClaimInsert+old, "23505")
	expectState(t, db, perClaimInsert+`(3,1,2,2,'IMPORT','ENTRY','R1','v2',repeat('b',64),'OPEN')`, "23514")
	// 第一行是全新来源，第二行已采用，不允许留下第一行的独占。
	expectState(t, db, perClaimInsert+`(4,1,2,2,'IMPORT','ENTRY','R2','v1',repeat('a',64),'OPEN'),`+old, "23505")
	perApproveBasis(t, db)
	mustExec(t, db, perClaimInsert+`(5,1,1,4,'IMPORT','ENTRY','R1','v2',repeat('b',64),'OPEN'),
 (6,2,3,3,'IMPORT','ENTRY','R1','v1',repeat('a',64),'OPEN')`)
	var applied, corrected, other, total int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FILTER (WHERE state='APPLIED' AND source_version='v1'),
 count(*) FILTER (WHERE revision_id=4 AND source_version='v2' AND state='OPEN'),
 count(*) FILTER (WHERE tenant_id=2 AND state='OPEN'),count(*) FROM hcm_per_claim`).Scan(&applied, &corrected, &other, &total))
	// 原采用、新更正、其他企业三条独立可见，不含未受理的全新行。
	if applied != 1 || corrected != 1 || other != 1 || total != 3 {
		t.Fatalf("原版本 %d，更正 %d，其他企业 %d，总行 %d", applied, corrected, other, total)
	}
}

// TestPEREffectStoreReceipt 后续修改不得使已登记的结果和指令脱节。
func TestPEREffectStoreReceipt(t *testing.T) {
	db := perEffectDB(t)
	mustExec(t, db, "BEGIN;"+perEffectRow+perEffectOne+";"+perApplyOne+"COMMIT;")
	expectState(t, db, `UPDATE hcm_execution SET state='READY',finished_at=NULL,receipt_key=NULL,result_ref=NULL WHERE id=1`, "23514")
	expectState(t, db, `UPDATE hcm_execution SET receipt_key='wrong' WHERE id=1`, "23514")
}
