// 编号规则收口、同日更正与计数器必须在一个事务里到达有效终版。
package migrations

import (
	"database/sql"
	"errors"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// incrementCounter 原计数器已经使用前六个号码。
func incrementCounter(t *testing.T) *sql.DB {
	t.Helper()
	db := policyPair9(t, "2028-02-01")
	adoptPER0009(t, db, 3)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_counter SET next_value=$1 WHERE tenant_id=1 AND id=3`, 7))
	return db
}

// confirmSuccessor 先收口一月 A，再核准二月 B。
func confirmSuccessor(t *testing.T, tx *sql.Tx) {
	t.Helper()
	seatWrite9(t, tx, closePolicy9, "2028-02-01", 4, 1, 3)
	seatWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-02-03", 1, 4, "REQUESTED")
}

// correctSuccessor 保留原二月起日，核准递增版号的替代规则。
func correctSuccessor(t *testing.T, tx *sql.Tx, id int64) {
	t.Helper()
	const request = `INSERT INTO hcm_per_policy
 (tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state,maker_binding_id)
 SELECT tenant_id,$1,kind,policy_key,revision_no+1,spec,approval_ref,digest,valid_from,'REQUESTED',maker_binding_id
 FROM hcm_per_policy WHERE tenant_id=1 AND id=$2`
	seatWrite9(t, tx, request, id, id-1)
	seatWrite9(t, tx, perVoid0009, "VOIDED", "2028-02-03", 1, id-1)
	seatWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-02-03", 1, id, "REQUESTED")
}

// TestPERIncrementCounterMissing 只核准新规则，遗漏改挂或只改一条计数器，均须整笔回滚。
func TestPERIncrementCounterMissing(t *testing.T) {
	db := incrementCounter(t)
	before := captureTrial8(t, db)
	tx := seatTx9(t, db)
	confirmSuccessor(t, tx)
	expectCommitState(t, tx, "23514")
	if len(PERDrift(before, captureTrial8(t, db))) != 0 {
		t.Fatal("拒绝后规则或水位改变")
	}
	// 一个规则有多条计数器时不能只核对其中一条。
	const other = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id) VALUES(1,8,'other',8,$1)`
	checkOK(t, execPER0004(t, db, other, 3))
	tx = seatTx9(t, db)
	confirmSuccessor(t, tx)
	seatWrite9(t, tx, counterChoice9, 4, 3)
	expectCommitState(t, tx, "23514")
	requireCounter(t, db, 3, 7)
}

// requireCounter 通过规则号与水位同时确认没有跳号或另起序列。
func requireCounter(t *testing.T, db *sql.DB, id, value int64) {
	t.Helper()
	const state = `SELECT count(*)=1 FROM hcm_per_counter
 WHERE tenant_id=1 AND series_key='permanent' AND policy_id=$1 AND next_value=$2`
	requireRollbackRows9(t, db, state, id, value)
}

// TestPERIncrementCounterFinal 允许跨过一次或多次同日起作废，原版收口仍指向 B。
func TestPERIncrementCounterFinal(t *testing.T) {
	for label, last := range map[string]int64{"一次替换": 5, "两次替换": 6} {
		t.Run(label, func(t *testing.T) {
			db := incrementCounter(t)
			tx := seatTx9(t, db)
			confirmSuccessor(t, tx)
			for id := int64(5); id <= last; id++ {
				correctSuccessor(t, tx, id)
			}
			seatWrite9(t, tx, counterChoice9, last, 3)
			checkOK(t, tx.Commit())
			// 重启和实际取号均使用最终规则。
			checkOK(t, Apply(t.Context(), db))
			requireRollbackRows9(t, db, `SELECT closed_by=4 FROM hcm_per_policy WHERE id=$1`, 3)
			requireCounter(t, db, last, 7)
			issueAfterChange(t, db, last)
		})
	}
}

// TestPERIncrementCounterLegacy 旧版能提交的漏改挂必须在升级前隔离，不能部分建索引。
func TestPERIncrementCounterLegacy(t *testing.T) {
	db := priorProtection(t)
	insertPER0009(t, db, perPolicy0009{id: 3, key: "permanent", from: "2028-01-01", state: "REQUESTED"})
	confirmPER0009(t, db, 3)
	adoptPER0009(t, db, 3)
	insertPER0009(t, db, perPolicy0009{id: 4, key: "permanent", from: "2028-02-01", state: "REQUESTED"})
	tx := seatTx9(t, db)
	confirmSuccessor(t, tx)
	checkOK(t, tx.Commit())
	// 旧版收到新许可也须完整回滚所有安装动作。
	isolatedRestart9(t, db, "23514", "ck_per_counter_current")
	requireCounter(t, db, 3, 1)
	requireStoredBodies9(t, db, per0011TrustedFingerprint)
}

// TestPERIncrementOtherKind 非编号规则按原约束执行，仍支持串行化收口。
func TestPERIncrementOtherKind(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, `UPDATE hcm_per_policy SET kind=$1 WHERE id IN (3,4)`, "MATCH")
	checkOK(t, tx.Commit())
	tx = snapshot9(t, db, sql.LevelSerializable)
	confirmSuccessor(t, tx)
	checkOK(t, tx.Commit())
	checkOK(t, Apply(t.Context(), db))
}

// issueAfterChange 调用真实取号逻辑，验证新旧两版交接后仍从七开始。
func issueAfterChange(t *testing.T, db *sql.DB, last int64) {
	t.Helper()
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	tx, err := client.Tx(t.Context())
	checkOK(t, err)
	rule := perstore.NumberRule{TenantID: 1, PolicyID: last, Series: "permanent", Prefix: "P", Width: 6}
	number, err := perstore.NextNumber(t.Context(), tx, rule)
	if err != nil || number != "P000007" {
		checkOK(t, tx.Rollback())
		t.Fatalf("换版后取号 %q，错误 %v", number, err)
	}
	checkOK(t, tx.Commit())
	requireCounter(t, db, last, 8)
}

// TestPERIncrementCounterClosed 后补计数器与旧库恢复都不得留下关闭版本的活动序列。
func TestPERIncrementCounterClosed(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	replacePolicy9(t, db, 4, false)
	const write = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id) VALUES(1,3,'permanent',7,$1)`
	policyCheck9{t, db}.expectState(write, "23514", 3)
	// 模拟先恢复数据，后启用触发器。
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, write, 3)
	checkOK(t, tx.Commit())
	isolatedRestart9(t, db, "23514", "ck_per_counter_current")
	requireCounter(t, db, 3, 7)
}

// TestPERIncrementCounterSnapshot 先建立旧快照，再由另一事务新建计数器。
func TestPERIncrementCounterSnapshot(t *testing.T) {
	for _, level := range []sql.IsolationLevel{sql.LevelDefault, sql.LevelRepeatableRead} {
		t.Run(level.String(), func(t *testing.T) {
			db := policyPair9(t, "2028-02-01")
			tx := snapshot9(t, db, level)
			adoptPER0009(t, db, 3)
			confirmSuccessor(t, tx)
			expectCommitState(t, tx, "23514")
			// 已提交的计数器保留，前版和待核版也须完整回滚。
			requireCounter(t, db, 3, 1)
			requireRollbackRows9(t, db, `SELECT count(*)=2 FROM hcm_per_policy WHERE closed_by IS NULL
 AND ((id=$1 AND state='CONFIRMED' AND valid_until IS NULL) OR (id=$2 AND state='REQUESTED'))`, 3, 4)
		})
	}
}

// TestPERIncrementCounterIsolation 即使没有现存引用，旧快照也无法证明没有并发采用。
func TestPERIncrementCounterIsolation(t *testing.T) {
	for _, level := range []sql.IsolationLevel{sql.LevelRepeatableRead, sql.LevelSerializable} {
		t.Run(level.String(), func(t *testing.T) {
			db := policyPair9(t, "2028-02-01")
			before := captureTrial8(t, db)
			tx := snapshot9(t, db, level)
			confirmSuccessor(t, tx)
			err := tx.Commit()
			var pg *pq.Error
			checkGuardError9(t, err, "23514", "ck_per_counter_isolation")
			// 只提示事务配置，不带企业、规则键或编号。
			if !errors.As(err, &pg) || pg.Message != "编号规则收口仅允许 READ COMMITTED 隔离级别" {
				t.Error("错误提示未精确说明隔离级别")
			}
			if len(PERDrift(before, captureTrial8(t, db))) != 0 {
				t.Error("高隔离级别拒绝后原账改变")
			}
		})
	}
}

// TestPERIncrementCounterCloseFirst 收口先提交，持有旧快照的采用方也不能沿用原版。
func TestPERIncrementCounterCloseFirst(t *testing.T) {
	for _, level := range []sql.IsolationLevel{sql.LevelDefault, sql.LevelRepeatableRead} {
		t.Run(level.String(), func(t *testing.T) {
			db := policyPair9(t, "2028-02-01")
			tx := snapshot9(t, db, level)
			replacePolicy9(t, db, 4, false)
			const insert = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id) VALUES(1,3,'permanent',1,$1)`
			_, err := tx.ExecContext(t.Context(), insert, 3)
			// 默认读已提交等待最终状态检查，可重复读在取得政策行共享锁时拒绝。
			if level == sql.LevelDefault {
				checkOK(t, err)
				expectCommitState(t, tx, "23514")
			} else {
				checkOK(t, tx.Rollback())
				requirePER0004SQLState(t, err, "40001")
			}
			requireRollbackRows9(t, db, `SELECT count(*)=0 FROM hcm_per_counter WHERE policy_id=$1`, 3)
		})
	}
}
