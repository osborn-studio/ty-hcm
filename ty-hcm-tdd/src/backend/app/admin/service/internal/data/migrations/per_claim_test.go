// 人事来源受理按企业隔离，同企业跨账套只能保留一份在办记录。
package migrations

import "testing"

// perClaimInsert 使用固定合成来源登记人事业务行。
const perClaimInsert = `INSERT INTO hcm_per_claim
 (id,tenant_id,book_id,revision_id,source_system,source_kind,source_key,source_version,digest,state) VALUES `

// TestPEREffectStoreClaim 验证跨账套防重、企业隔离和释放后重新受理。
func TestPEREffectStoreClaim(t *testing.T) {
	db := perRevisionDB(t)
	// 原账套先受理来源业务行 R1 的第一版。
	mustExec(t, db, perClaimInsert+`(1,1,1,1,'IMPORT','ENTRY','R1','v1',repeat('a',64),'OPEN')`)
	// 同企业另一账套即使更换来源版本，也不能同时受理同一业务行。
	expectState(t, db, perClaimInsert+`(2,1,2,2,'IMPORT','ENTRY','R1','v2',repeat('a',64),'OPEN')`, "23505")
	// 另一企业可以独立受理完全相同的来源。
	mustExec(t, db, perClaimInsert+`(3,2,3,3,'IMPORT','ENTRY','R1','v1',repeat('a',64),'OPEN')`)
	mustExec(t, db, `INSERT INTO hcm_flow_rule
     (id,tenant_id,book_id,rule_key,revision_no,company_key,business_code,form_key,scope_spec,nodes,published_by,valid_from,valid_until)
     VALUES (10,1,1,'review',1,'one','PER','entry','{}','[{}]',1,'2028-01-01','2029-01-01');
     UPDATE hcm_revision SET approval_state='WITHDRAWN',submitted_at='2028-02-01',snapshot='{}',flow_rule_id=10,
     submitter_binding_id=1,accept_no='R-1' WHERE id=1`)
	// 原受理结束后释放来源，并推进乐观版本。
	mustExec(t, db, `UPDATE hcm_per_claim SET state='RELEASED',closed_at=now(),version=version+1 WHERE id=1`)
	// 释放后同企业另一账套可以受理第二版来源。
	mustExec(t, db, perClaimInsert+`(2,1,2,2,'IMPORT','ENTRY','R1','v2',repeat('a',64),'OPEN')`)
	var released, claimed, total int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
	 count(*) FILTER (WHERE id=1 AND state='RELEASED' AND closed_at IS NOT NULL AND version=2),
	 count(*) FILTER (WHERE id=2 AND state='OPEN' AND source_version='v2'),count(*) FROM hcm_per_claim`).Scan(&released, &claimed, &total))
	// 回读释放行、新受理行和总行数，确认失败写入没有残留。
	if released != 1 || claimed != 1 || total != 3 {
		t.Fatalf("释放行=%d，新受理行=%d，总行数=%d", released, claimed, total)
	}
}
