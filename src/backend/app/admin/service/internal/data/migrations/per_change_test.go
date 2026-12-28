// 人事变更的受理、修订、审计事件和前后像必须共同属于一次操作。
package migrations

import (
	"database/sql"
	"errors"
	"testing"
)

// perChangeInsert 受控前后像仅使用引用。
const perChangeInsert = `INSERT INTO hcm_per_change(id,tenant_id,book_id,command_id,revision_id,object_kind,
 object_id,object_version,before_ref,after_ref,event_id) VALUES `

// perAuditDB 提供同账两条不同命令和另一账套的一条命令。
func perAuditDB(t *testing.T) *sql.DB {
	t.Helper()
	db := perTimeline(t)
	seedPERAudit(t, db)
	return db
}

// seedPERAudit 为不同目录版本装入相同合成事实，不改变原夹具顺序。
func seedPERAudit(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, perCommandInsert+"(1,1,1,'U1','PER_EDIT','A'"+perRequestTail+
		",(2,1,2,'U1','PER_EDIT','B'"+perRequestTail+",(3,1,1,'U2','PER_EDIT','C'"+perRequestTail)
	mustExec(t, db, `INSERT INTO hcm_event(id,tenant_id,book_id,command_id,trace_id,object_key,
 event_code,actor_key,outcome,details,previous_version,new_version) VALUES
 (1,1,1,1,'trace','A','PER_EDIT','U1','OK','{}',1,2),
 (2,1,2,2,'trace','B','PER_EDIT','U1','OK','{}',1,2),
 (3,1,1,3,'trace','C','PER_EDIT','U2','OK','{}',1,2)`)
	// 显式编号后同步序列，后续按默认序列写入审计事件不撞主键。
	mustExec(t, db, "SELECT setval(pg_get_serial_sequence('hcm_event','id'), GREATEST((SELECT COALESCE(max(id),0) FROM hcm_event),1))")
}

// TestPEREffectStoreAudit 不能拼接不同命令、事件或修订，不能覆盖已写入的前后像。
func TestPEREffectStoreAudit(t *testing.T) {
	db := perAuditDB(t)
	const row = `(1,1,1,1,1,'EMPLOYMENT',31,2,'BEFORE','AFTER',`
	expectState(t, db, perChangeInsert+row+"2)", "23503")
	expectState(t, db, perChangeInsert+row+"3)", "23503")
	expectState(t, db, perChangeInsert+`(1,1,1,1,2,'EMPLOYMENT',31,2,'BEFORE','AFTER',1)`, "23503")
	expectState(t, db, perChangeInsert+`(1,1,1,2,1,'EMPLOYMENT',31,2,'BEFORE','AFTER',1)`, "23503")
	mustExec(t, db, perChangeInsert+row+"1)")
	// 同一对象版本跨账套也不能再写第二套历史。
	expectState(t, db, perChangeInsert+`(2,1,2,2,2,'EMPLOYMENT',31,2,'A','B',2)`, "23505")
	expectState(t, db, "UPDATE hcm_per_change SET after_ref='fake' WHERE id=1", "23514")
	expectState(t, db, "DELETE FROM hcm_per_change WHERE id=1", "23514")
}

// TestPEREffectStoreRollback 受控像无效时，雇佣版本、业务事件与本次变更应同时回滚。
func TestPEREffectStoreRollback(t *testing.T) {
	db := perAuditDB(t)
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), `UPDATE hcm_per_employment SET version=2 WHERE id=31 AND version=1;
 INSERT INTO hcm_event(id,tenant_id,book_id,command_id,trace_id,object_key,event_code,actor_key,outcome,details)
 VALUES(4,1,1,1,'trace','A','PER_EDIT','U1','OK','{}')`)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), perChangeInsert+`(4,1,1,1,1,'EMPLOYMENT',31,2,'BEFORE',' ',4)`)
	checkOK(t, tx.Rollback())
	// 必须是前后像检查拒绝，其他环境错误不得充当证据。
	var state interface{ SQLState() string }
	if !errors.As(err, &state) || state.SQLState() != "23514" {
		t.Fatalf("空后像应失败，得到 %v", err)
	}
	var version, events, changes int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT version,(SELECT count(*) FROM hcm_event WHERE id=4),
 (SELECT count(*) FROM hcm_per_change) FROM hcm_per_employment WHERE id=31`).Scan(&version, &events, &changes))
	if version != 1 || events != 0 || changes != 0 {
		t.Fatalf("回滚结果为版本 %d，新增事件 %d，变更 %d", version, events, changes)
	}
}
