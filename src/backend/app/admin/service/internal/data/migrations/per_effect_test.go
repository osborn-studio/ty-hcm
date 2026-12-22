// 修订内每个真实业务来源各有一条采用结果，和指令回执原子提交。
package migrations

import (
	"database/sql"
	"testing"
)

// perExecutionRow 构造合成指令，只使用已有的企业绑定。
const perExecutionRow = `INSERT INTO hcm_execution(id,tenant_id,book_id,revision_id,initiator_binding_id,
 executor_key,due_at,owner_member_id,handler_code,input_digest,instruction_key,effect_key) VALUES `

// perEffectRow 模拟人事指令对受控来源的采用结果。
const perEffectRow = `INSERT INTO hcm_per_effect(id,tenant_id,book_id,revision_id,execution_id,
 source_system,source_kind,source_key,source_version,digest,result_ref,applied_at) VALUES `

// perEffectOne 对受理行 R1 的第一版生效。
const perEffectOne = `(11,1,1,1,1,'IMPORT','ENTRY','R1','v1',repeat('a',64),'RESULT1',now())`

// perOpenOne 合成在办来源，版本标识不使用文件位置。
const perOpenOne = `(1,1,1,1,'IMPORT','ENTRY','R1','v1',repeat('a',64),'OPEN')`

// perApplyOne 采用在办来源，并写入同一指令的最终回执。
const perApplyOne = `UPDATE hcm_per_claim SET state='APPLIED',closed_at=now(),version=version+1 WHERE id=1;
 UPDATE hcm_execution SET state='APPLIED',version=version+1,finished_at=now(),receipt_key='ACK1',result_ref='RESULT1' WHERE id=1;`

// perEffectDB 准备隔离的两账套指令和一项在办来源。
func perEffectDB(t *testing.T) *sql.DB {
	t.Helper()
	db := perRevisionDB(t)
	mustExec(t, db, perExecutionRow+`
 (1,1,1,1,1,'worker',now(),1,'PER_ENTRY',repeat('a',64),'I1','E1'),
 (2,1,2,2,1,'worker',now(),1,'PER_ENTRY',repeat('b',64),'I2','E2')`)
	mustExec(t, db, perClaimInsert+perOpenOne)
	return db
}

// TestPEREffectStoreAdopt 同版本禁止跨账套重复采用，原结果可回读，另一个账套的指令不可串接。
func TestPEREffectStoreAdopt(t *testing.T) {
	db := perEffectDB(t)
	mustExec(t, db, "BEGIN;"+perEffectRow+perEffectOne+";"+perApplyOne+"COMMIT;")
	expectState(t, db, perEffectRow+`(12,1,2,2,2,'IMPORT','ENTRY','R1','v1',repeat('a',64),'R',now())`, "23505")
	expectState(t, db, perEffectRow+`(12,1,1,1,2,'IMPORT','ENTRY','R2','v1',repeat('b',64),'R',now())`, "23503")
	var total int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM hcm_per_effect e
 JOIN hcm_execution x ON x.id=e.execution_id AND x.revision_id=e.revision_id
 JOIN hcm_per_claim c ON c.revision_id=e.revision_id AND c.source_key=e.source_key
 WHERE e.result_ref='RESULT1' AND x.receipt_key='ACK1' AND c.state='APPLIED'`).Scan(&total))
	// 错账及重复尝试不产生新结果。
	if total != 1 {
		t.Fatalf("原结果与原回执联合回读应为 1，实际 %d", total)
	}
}
