// 政策使用历史和作废互斥，覆盖计数器换版和并发事务的两种提交顺序。
package migrations

import (
	"database/sql"
	"testing"
)

// counterChoice9 只改变已采用的政策号，不改序列。
const counterChoice9 = `UPDATE hcm_per_counter SET policy_id=$1 WHERE id=$2`

// policyPair9 准备一份已确认的编号政策和一份同键待核后继。
func policyPair9(t *testing.T, day string) *sql.DB {
	t.Helper()
	db := orgDB(t)
	preparePER0009(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	insertPER0009(t, db, perPolicy0009{id: 3, key: "permanent", from: "2028-01-01", state: "REQUESTED"})
	confirmPER0009(t, db, 3)
	insertPER0009(t, db, perPolicy0009{id: 4, key: "permanent", from: day, state: "REQUESTED"})
	return db
}

// TestPER0009CounterMove 不能用另一键或事后换挂使原采用事实消失。
func TestPER0009CounterMove(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	adoptPER0009(t, db, 3)
	insertPER0009(t, db, perPolicy0009{id: 5, key: "other", from: "2028-02-01", state: "REQUESTED"})
	confirmPER0009(t, db, 5)
	policyCheck9{t, db}.expectState(counterChoice9, "23514", 5, 3)
	// 新保护已禁止只收口不改挂。模拟旧库恢复，仍需独立拒绝事后补挂。
	tx := recoveryTx9(t, db)
	confirmSuccessor(t, tx)
	checkOK(t, tx.Commit())
	requireCounter(t, db, 3, 1)
	policyCheck9{t, db}.expectState(counterChoice9, "23514", 4, 3)
}

// TestPER0009CounterClose 在核准后继的同一事务内可推进计数器，不能回退或再作废原版。
func TestPER0009CounterClose(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	adoptPER0009(t, db, 3)
	tx := seatTx9(t, db)
	seatWrite9(t, tx, closePolicy9, "2028-02-01", 4, 1, 3)
	seatWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-01-02", 1, 4, "REQUESTED")
	seatWrite9(t, tx, counterChoice9, 4, 3)
	checkOK(t, tx.Commit())
	// 原版虽无直接引用，仍受收口历史保护。
	policyCheck9{t, db}.expectState(perVoid0009, "23514", "VOIDED", "2028-02-02", 1, 3)
	policyCheck9{t, db}.expectState(counterChoice9, "23514", 3, 3)
	checkOK(t, Apply(t.Context(), db))
}

// TestPER0009KeepPolicy 引用已经写入的历史不能以删除或改挂有效新版本抹掉。
func TestPER0009KeepPolicy(t *testing.T) {
	db := policyReferences9(t)
	checkPER0009Replacement(t, db)
	const attach = `UPDATE hcm_per_registration SET template_id=$1 WHERE id=$2`
	checkOK(t, execPER0004(t, db, attach, 4, 12))
	// 先核准另一版本，证明失败来自改挂而非新版状态。
	insertPER0009(t, db, perPolicy0009{id: 5, key: "another", from: "2028-04-01", state: "REQUESTED"})
	confirmPER0009(t, db, 5)
	t.Run("移除模板", func(t *testing.T) { policyCheck9{t, db}.expectState(attach, "23514", nil, 12) })
	t.Run("改挂编制", func(t *testing.T) {
		policyCheck9{t, db}.expectState(`UPDATE hcm_per_capacity SET policy_id=$1 WHERE id=$2`, "23514", 5, 83)
	})
	t.Run("删除引用", func(t *testing.T) {
		policyCheck9{t, db}.expectState(`DELETE FROM hcm_per_period_lock WHERE id=$1`, "23514", 102)
	})
}

// TestPER0009PolicyOrder 在第一连接取快照后由另一连接提交，分别测试先采用和先作废。
func TestPER0009PolicyOrder(t *testing.T) {
	for _, level := range []sql.IsolationLevel{sql.LevelDefault, sql.LevelRepeatableRead} {
		t.Run(level.String()+"先采用", func(t *testing.T) { adoptFirst9(t, level) })
		t.Run(level.String()+"先作废", func(t *testing.T) { voidFirst9(t, level) })
	}
}

// snapshot9 用同一政策行固定读快照，避免以延时推断执行先后。
func snapshot9(t *testing.T, db *sql.DB, level sql.IsolationLevel) *sql.Tx {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{Isolation: level})
	checkOK(t, err)
	var confirmed bool
	checkOK(t, tx.QueryRowContext(t.Context(), `SELECT state='CONFIRMED' FROM hcm_per_policy WHERE id=$1`, 3).Scan(&confirmed))
	if !confirmed {
		t.Fatal("未取得核准版本快照")
	}
	return tx
}

// adoptFirst9 即使快照看不到后提交的计数器也必须拒绝作废。
func adoptFirst9(t *testing.T, level sql.IsolationLevel) {
	t.Helper()
	db := policyPair9(t, "2028-01-01")
	tx := snapshot9(t, db, level)
	adoptPER0009(t, db, 3)
	_, err := tx.ExecContext(t.Context(), perVoid0009, "VOIDED", "2028-01-03", 1, 3)
	checkOK(t, tx.Rollback())
	requirePER0004SQLState(t, err, "23514")
}

// voidFirst9 旧快照下尝试采用会被 PostgreSQL 的行锁拒绝，默认隔离级别则读到作废状态。
func voidFirst9(t *testing.T, level sql.IsolationLevel) {
	t.Helper()
	db := policyPair9(t, "2028-01-01")
	tx := snapshot9(t, db, level)
	replacePolicy9(t, db, 4, true)
	const insert = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id) VALUES(1,3,'permanent',1,$1)`
	_, err := tx.ExecContext(t.Context(), insert, 3)
	checkOK(t, tx.Rollback())
	want := "23514"
	if level == sql.LevelRepeatableRead {
		want = "40001"
	}
	requirePER0004SQLState(t, err, want)
}
