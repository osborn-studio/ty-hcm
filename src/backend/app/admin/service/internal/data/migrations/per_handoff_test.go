// 外部交接以服务端稳定编号去重，超时不更换编号，也不直接重写人事事实。
package migrations

import "testing"

// perHandoffRow 仅保存交接项目和受控引用。
const perHandoffRow = `INSERT INTO hcm_per_handoff(id,tenant_id,book_id,revision_id,employment_id,
 kind,source_item,period_key,owner_key,instruction_key,state,payload_ref,prior_id) VALUES `

// perPayrollHandoff 合成期间交接，不产生对外投递。
const perPayrollHandoff = `(1,1,1,1,31,'PAY','ITEM','202802','Q','H1','PENDING','DATA',NULL)`

// TestPEREffectStoreHandoff 同一指令跨账不重复办理，同修订同事项不得换指令重投。
func TestPEREffectStoreHandoff(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perHandoffRow+perPayrollHandoff)
	expectState(t, db, perHandoffRow+`(2,1,2,2,31,'PAY','X','202802','Q','H1','PENDING','B',NULL)`, "23505")
	expectState(t, db, perHandoffRow+`(2,1,1,1,31,'PAY','ITEM','202802','Q','H2','PENDING','B',NULL)`, "23505")
	expectState(t, db, perHandoffRow+`(2,1,2,2,31,'PAY','X','202802','Q','H2','PENDING','B',1)`, "23503")
	// 先转核验，收到有效确认才能关闭。
	mustExec(t, db, "UPDATE hcm_per_handoff SET state='CHECKING',version=2,attempt=1,next_check_at=now() WHERE id=1")
	expectState(t, db, "UPDATE hcm_per_handoff SET instruction_key='NEW',version=3 WHERE id=1", "23514")
	expectState(t, db, "UPDATE hcm_per_handoff SET state='CONFIRMED',version=3 WHERE id=1", "23514")
	mustExec(t, db, "UPDATE hcm_per_handoff SET state='CONFIRMED',receipt_ref='ACK',next_check_at=NULL,version=3 WHERE id=1")
	expectState(t, db, "UPDATE hcm_per_handoff SET receipt_ref='OTHER',version=4 WHERE id=1", "23514")
	mustExec(t, db, perHandoffRow+`(2,1,1,1,31,'PAY','DIFF','202802','Q','H2','PENDING','B',1)`)
	var count int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_per_handoff h JOIN hcm_per_handoff p ON p.id=h.prior_id
 WHERE p.receipt_ref='ACK' AND p.instruction_key='H1' AND h.instruction_key='H2'`).Scan(&count))
	if count != 1 {
		t.Fatalf("原回执及补差应能联合回读，实际 %d", count)
	}
}

// TestPEREffectStoreHandoffCorrection 无雇佣交接必须命中本修订本人事纠错目标。
func TestPEREffectStoreHandoffCorrection(t *testing.T) {
	db := perPeople(t)
	const item = `(1,1,1,1,NULL,'CORRECTION','PERSON','202802','Q','H1','PENDING','DATA',NULL)`
	expectState(t, db, perHandoffRow+item, "23514")
	mustExec(t, db, `INSERT INTO hcm_per_resolution
 (tenant_id,book_id,revision_id,ordinal,kind,target_type,target_key,old_person_id,new_person_id,before_ref,after_ref,proof_ref)
 VALUES (1,1,1,1,'OWNER','HANDOFF','H1',11,12,'A','B','APPROVED')`)
	mustExec(t, db, perHandoffRow+item)
	expectState(t, db, perHandoffRow+`(2,1,1,1,NULL,'CORRECTION','OTHER','202802','Q','H2','PENDING','DATA',NULL)`, "23514")
	expectState(t, db, "DELETE FROM hcm_per_handoff WHERE id=1", "23514")
}
