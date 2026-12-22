// 退回或终止后可重新受理，执行结果未知时不可提前释放。
package migrations

import "testing"

// perReleaseClaim 只对未关闭的来源进行版本更新。
const perReleaseClaim = "UPDATE hcm_per_claim SET state='RELEASED',version=version+1,closed_at=now() WHERE id=1 AND version=1"

// TestPEREffectStoreUnresolved 已派发、核验中或尚未封止的来源不能再次受理。
func TestPEREffectStoreUnresolved(t *testing.T) {
	db := perEffectDB(t)
	expectState(t, db, perReleaseClaim, "23514")
	mustExec(t, db, "UPDATE hcm_execution SET state='CHECKING',attempt_no=1 WHERE id=1")
	expectState(t, db, perReleaseClaim, "23514")
	// 确认终止并保留封止凭据后，其他账套才能受理。
	mustExec(t, db, "UPDATE hcm_execution SET state='TERMINATED',finished_at=now(),evidence_ref='SEALED' WHERE id=1")
	mustExec(t, db, perReleaseClaim)
	mustExec(t, db, perClaimInsert+`(2,1,2,2,'IMPORT','ENTRY','R1','v1',repeat('a',64),'OPEN')`)
}

// TestPEREffectStoreReturned 退回前不可抢办，退回并注明原因后按新修订重新登记。
func TestPEREffectStoreReturned(t *testing.T) {
	db := perRevisionDB(t)
	mustExec(t, db, `INSERT INTO hcm_flow_rule
 (id,tenant_id,book_id,rule_key,revision_no,company_key,business_code,form_key,scope_spec,nodes,published_by,valid_from,valid_until)
 VALUES (10,1,1,'review',1,'one','PER','entry','{}','[{}]',1,'2028-01-01','2029-01-01');
 UPDATE hcm_revision SET approval_state='PENDING',current_step=1,submitted_at='2028-02-01',snapshot='{}',flow_rule_id=10,
 submitter_binding_id=1,accept_no='R-1' WHERE id=1`)
	mustExec(t, db, perClaimInsert+perOpenOne)
	expectState(t, db, perReleaseClaim, "23514")
	mustExec(t, db, `BEGIN;UPDATE hcm_revision SET approval_state='RETURNED',decision_reason='补材料',current_step=NULL WHERE id=1;`+
		perReleaseClaim+";"+perClaimInsert+`(2,1,2,2,'IMPORT','ENTRY','R1','v2',repeat('b',64),'OPEN');COMMIT;`)
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_per_claim a JOIN hcm_per_claim b ON b.source_key=a.source_key
 WHERE a.state='RELEASED' AND b.state='OPEN' AND b.revision_id=2 AND a.revision_id=1`).Scan(&n))
	// 历史与新版本均保留。
	if n != 1 {
		t.Fatalf("退回再办回读 %d 组", n)
	}
}
