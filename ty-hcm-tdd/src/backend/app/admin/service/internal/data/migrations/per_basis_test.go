// 核准引用以任职段、版本和期间定位；改正后仍能按原来源回查。
package migrations

import (
	"database/sql"
	"testing"
)

// perInsertBasis 使用任职段 S1，测试数据不含个人信息。
const perInsertBasis = `INSERT INTO hcm_per_basis
 (id,tenant_id,origin_book_id,revision_id,segment_id,kind,source_key,object_key,source_version,
 evidence,facts,digest,valid_from,valid_until) VALUES `

// perOriginalBasis 为 S1 第一版岗位核准事实。
const perOriginalBasis = `(51,1,1,1,41,'POSITION','PLATFORM','P11',1,
 'A1','{"positionId":11,"version":1}',repeat('a',64),'2028-02-01','2028-02-16')`

// TestPEREmploymentStoreBasis 同一岗位版本不得重复，互相冲突的来源不能同时生效。
func TestPEREmploymentStoreBasis(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perInsertBasis+perOriginalBasis)
	// 不同岗位源版本即使有不同凭据也不能争同一期间。
	expectState(t, db, perInsertBasis+`(52,1,1,1,41,'POSITION','OTHER','P11',2,
     'A2','{"positionId":11,"version":2}',repeat('b',64),'2028-02-08','2028-02-16')`, "23P01")
	const invalid = `(52,1,1,1,42,'POSITION','PLATFORM','P12',`
	const end = `,'2028-02-16','2028-03-01')`
	expectState(t, db, perInsertBasis+invalid+`0,'A','{"version":0}',repeat('b',64)`+end, "23514")
	expectState(t, db, perInsertBasis+invalid+`1,'A','[]',repeat('b',64)`+end, "23514")
	expectState(t, db, perInsertBasis+invalid+`1,'A','{}',repeat('b',64)`+end, "23514")
	expectState(t, db, perInsertBasis+invalid+`1,'A','{"version":1}','bad'`+end, "23514")
	expectState(t, db, perInsertBasis+invalid+`1,' ','{"version":1}',repeat('b',64)`+end, "23514")
}

// perApproveBasis 建立指向原办件 1 的独立获批更正单。
func perApproveBasis(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `BEGIN;
    INSERT INTO hcm_flow_rule
     (id,tenant_id,book_id,rule_key,revision_no,company_key,business_code,form_key,scope_spec,nodes,published_by,valid_from,valid_until)
     VALUES (10,1,1,'review',1,'one','PER','entry','{}','[{}]',1,'2028-01-01','2029-01-01');
    INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key,correction_of_id)
     VALUES (4,1,1,'PER','A-CORR','one',1);
    INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload,
     approval_state,submitted_at,snapshot,flow_rule_id,submitter_binding_id,accept_no)
     VALUES (4,1,1,4,1,1,1,'entry','v1','{}','APPROVED','2028-02-02','{}',10,1,'R-4');
    COMMIT;`)
}

// TestPEREmploymentStoreHistory 更正只能替代旧行，原版本仍须按修订查询。
func TestPEREmploymentStoreHistory(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perInsertBasis+perOriginalBasis)
	perApproveBasis(t, db)
	expectState(t, db, "UPDATE hcm_per_basis SET replaced_by=2 WHERE id=51", "23514")
	expectState(t, db, "UPDATE hcm_per_basis SET replaced_by=3 WHERE id=51", "23514")
	expectState(t, db, "UPDATE hcm_per_basis SET source_version=2 WHERE id=51", "23514")
	mustExec(t, db, "BEGIN;UPDATE hcm_per_basis SET replaced_by=4 WHERE id=51;"+perInsertBasis+
		`(52,1,1,4,41,'POSITION','PLATFORM','P11',2,'A2','{"positionId":11,"version":2}',repeat('b',64),'2028-02-01','2028-02-16'); COMMIT;`)
	expectState(t, db, "DELETE FROM hcm_per_basis WHERE id=51", "23514")
	expectState(t, db, "UPDATE hcm_per_basis SET evidence='new' WHERE id=51", "23514")
	var original, current int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FILTER (WHERE source_version=1 AND revision_id=1 AND replaced_by=4 AND evidence='A1'),
     count(*) FILTER (WHERE source_version=2 AND revision_id=4 AND replaced_by IS NULL) FROM hcm_per_basis WHERE segment_id=41`).Scan(&original, &current))
	// 两者均须存在且唯一。
	if original != 1 || current != 1 {
		t.Fatalf("原始和当前版本数量为 %d、%d", original, current)
	}
}
