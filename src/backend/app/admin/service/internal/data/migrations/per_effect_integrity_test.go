// 提交以后从来源端修改，也不能把人事事实指向别的账套或命令。
package migrations

import (
	"errors"
	"testing"
)

// TestPEREffectStoreEventOrigin 已记入人事历史的事件不能事后转给其他命令，其他事件保留原限制。
func TestPEREffectStoreEventOrigin(t *testing.T) {
	db := perAuditDB(t)
	mustExec(t, db, perChangeInsert+`(1,1,1,1,1,'EMPLOYMENT',31,2,'A','B',1)`)
	expectState(t, db, "UPDATE hcm_event SET command_id=3 WHERE id=1", "23503")
	expectState(t, db, "UPDATE hcm_event SET book_id=2,command_id=2 WHERE id=1", "23503")
	// 重装不能解绑已完成的审计。
	orgInstall(t, db)
	expectState(t, db, "UPDATE hcm_event SET command_id=NULL WHERE id=1", "23503")
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM hcm_event WHERE id=1 AND book_id=1 AND command_id=1").Scan(&n))
	if n != 1 {
		t.Fatal("事件与原受理脱节")
	}
}

// TestPEREffectStoreAtomicFailure 同一事务先办业务再写故障事件，无效回执和受控像均不得留下部分变更。
func TestPEREffectStoreAtomicFailure(t *testing.T) {
	db := perAuditDB(t)
	for _, bad := range []string{
		"INSERT INTO hcm_event(tenant_id) VALUES(1)",
		perChangeInsert + `(1,1,1,1,1,'EMPLOYMENT',31,2,' ','AFTER',1)`,
		perHandoffRow + `(2,1,1,1,31,'PAY','ITEM','202802','Q','H2','CONFIRMED','DATA',NULL)`,
	} {
		tx, err := db.BeginTx(t.Context(), nil)
		checkOK(t, err)
		_, err = tx.ExecContext(t.Context(), "UPDATE hcm_per_employment SET version=version+1 WHERE id=31")
		checkOK(t, err)
		_, err = tx.ExecContext(t.Context(), bad)
		checkOK(t, tx.Rollback())
		checkPERRollbackState(t, err)
	}
	var v int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT version FROM hcm_per_employment WHERE id=31").Scan(&v))
	if v != 1 {
		t.Fatalf("出现未回滚的业务版本 %d", v)
	}
}

// checkPERRollbackState 只接受必填列或检查约束拒绝。
func checkPERRollbackState(t *testing.T, err error) {
	t.Helper()
	// 每项均须被数据库明确拒绝。
	var state interface{ SQLState() string }
	if !errors.As(err, &state) || (state.SQLState() != "23502" && state.SQLState() != "23514") {
		t.Fatalf("未按预期拒绝 %v", err)
	}
}
