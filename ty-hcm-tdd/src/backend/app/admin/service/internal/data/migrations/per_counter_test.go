// 人员永久号计数器在真实 PostgreSQL 隔离模式中验证事务行锁顺序发号。
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
)

// perNumberResult 在并发协程间传回发号结果，避免直接操作测试对象。
type perNumberResult struct {
	// number 是事务成功提交后分配的永久号。
	number int64
	// err 是发号事务或回滚产生的错误。
	err error
}

// TestPERPersonStoreCounter 验证两个并发事务取得连续号码并各推进一次版本。
func TestPERPersonStoreCounter(t *testing.T) {
	db := orgDB(t)
	seedPERCounter(t, db)
	start := make(chan struct{})
	results := make(chan perNumberResult, 2)
	// 两个事务同时开始，通过同一计数器行锁串行发号。
	for range 2 {
		go func() { results <- issuePERNumber(t.Context(), db, start) }()
	}
	close(start)
	first, second := <-results, <-results
	checkOK(t, errors.Join(first.err, second.err))
	// 两个号码必须不同，并且恰好覆盖初始序号及其后继。
	pair := (first.number == 7 && second.number == 8) || (first.number == 8 && second.number == 7)
	if !pair {
		t.Fatalf("并发发号结果不符：%d、%d", first.number, second.number)
	}
	checkPERCounterState(t, db)
}

// seedPERCounter 建立编号规则及下一个序号为七的租户计数器。
func seedPERCounter(t *testing.T, db *sql.DB) {
	t.Helper()
	seedBook(t, db)
	mustExec(t, db, `INSERT INTO hcm_tenant_guard(tenant_id) VALUES (1) ON CONFLICT DO NOTHING`)
	seedPERSeries(t, db)
}

// seedPERSeries 独立装入规则和发号序列，便于与人员回滚用例复用。
func seedPERSeries(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hcm_per_policy
 (id,tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,valid_until) VALUES
 (81,1,'NUMBER','permanent',1,'{"prefix":"P","width":6}','approval-1',repeat('a',64),'2028-01-01',NULL)`)
	mustExec(t, db, `INSERT INTO hcm_per_counter(tenant_id,series_key,policy_id,next_value)
 VALUES (1,'permanent',81,7)`)
}

// issuePERNumber 在独立事务内锁定计数器、推进序号并提交已分配号码。
func issuePERNumber(ctx context.Context, db *sql.DB, start <-chan struct{}) perNumberResult {
	<-start
	tx, err := db.BeginTx(ctx, nil)
	// 事务开启失败时直接返回，不产生号码。
	if err != nil {
		return perNumberResult{err: err}
	}
	defer cleanup.Finish(tx.Rollback)
	number, err := lockPERNumber(ctx, tx)
	// 锁行失败立即回滚，同时保留回滚错误。
	if err != nil {
		return perNumberResult{err: errors.Join(err, tx.Rollback())}
	}
	// 推进失败同样不得提交已读取的号码。
	if err = advancePERCounter(ctx, tx, number); err != nil {
		return perNumberResult{err: errors.Join(err, tx.Rollback())}
	}
	return perNumberResult{number: number, err: tx.Commit()}
}

// lockPERNumber 使用行锁读取当前可分配序号。
func lockPERNumber(ctx context.Context, tx *sql.Tx) (int64, error) {
	var number int64
	err := tx.QueryRowContext(ctx, `SELECT next_value FROM hcm_per_counter
 WHERE tenant_id=$1 AND series_key=$2 AND policy_id=$3 FOR UPDATE`, 1, "permanent", 81).Scan(&number)
	return number, err
}

// advancePERCounter 按锁定旧值推进序号和乐观版本，并要求恰好更新一行。
func advancePERCounter(ctx context.Context, tx *sql.Tx, number int64) error {
	result, err := tx.ExecContext(ctx, `UPDATE hcm_per_counter
 SET next_value=next_value+1,version=version+1,updated_at=CURRENT_TIMESTAMP
 WHERE tenant_id=$1 AND series_key=$2 AND policy_id=$3 AND next_value=$4`, 1, "permanent", 81, number)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	// 行数异常表示发号前提已变化，必须回滚。
	if err != nil || affected != 1 {
		return fmt.Errorf("推进计数器影响行数为 %d：%w", affected, err)
	}
	return nil
}

// checkPERCounterState 核对两次发号后的下一序号和版本。
func checkPERCounterState(t *testing.T, db *sql.DB) {
	t.Helper()
	var nextValue, version int64
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT next_value,version FROM hcm_per_counter
 WHERE tenant_id=$1 AND series_key=$2 AND policy_id=$3`, 1, "permanent", 81).Scan(&nextValue, &version))
	// 两次成功事务分别消费一个序号并增加一次版本。
	if nextValue != 9 || version != 3 {
		t.Fatalf("计数器最终状态不符：next_value=%d，version=%d", nextValue, version)
	}
}
