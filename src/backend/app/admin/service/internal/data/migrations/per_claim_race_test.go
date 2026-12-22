// 同一来源或受理号由两笔独立事务争用，按数据库实际命中的索引判断互斥。
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/cleanup"
)

// perRaceWrite 保存固定语句与各自的绑定值。
type perRaceWrite struct {
	// statement 是测试内的静态插入语句。
	statement string
	// args 是当前写入方独立的参数。
	args []any
}

// run 在双方都成功开始事务后发起写入，开启失败也要释放另一方。
func (w perRaceWrite) run(ctx context.Context, db *sql.DB, barrier *sync.WaitGroup) error {
	tx, err := db.BeginTx(ctx, nil)
	barrier.Done()
	// 建立连接失败不能计为唯一冲突。
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	barrier.Wait()
	// 合并写入和提交阶段的数据库结果。
	if _, err = tx.ExecContext(ctx, w.statement, w.args...); err != nil {
		return err
	}
	return tx.Commit()
}

// checkPERUniqueRace 只接受一次成功与一次指定索引冲突，排除主键碰撞和其他约束。
func checkPERUniqueRace(t *testing.T, db *sql.DB, index string, writes [2]perRaceWrite) {
	t.Helper()
	var barrier sync.WaitGroup
	barrier.Add(len(writes))
	results := make(chan error, len(writes))
	// 两个事务均已结束才开始校验，回读不会漏掉迟到的提交。
	for _, w := range writes {
		go func() { results <- w.run(t.Context(), db, &barrier) }()
	}
	first, second := <-results, <-results
	// 不预设提交次序，把失败候选放在第二位。
	if second == nil {
		first, second = second, first
	}
	var conflict *pq.Error
	if first != nil || !errors.As(second, &conflict) || conflict.SQLState() != "23505" || conflict.Constraint != index {
		t.Fatalf("要求恰好一次成功和一次 %s 唯一冲突，实际 %v、%v", index, first, second)
	}
}

// TestPEREffectStoreClaimRace 同企业两个合法账套并发登记同一来源，仅一个事务登记成功。
func TestPEREffectStoreClaimRace(t *testing.T) {
	db := perRevisionDB(t)
	const insert = perClaimInsert + `($1,1,$2,$3,'IMPORT','ENTRY','R1','v1',repeat('a',64),'OPEN')`
	// 两个合法账套使用各自的修订，只有来源相同。
	checkPERUniqueRace(t, db, "ux_per_claim_open", [2]perRaceWrite{
		{insert, []any{101, 1, 1}},
		{insert, []any{102, 2, 2}},
	})
	checkPERClaimRaceRows(t, db)
}

// checkPERClaimRaceRows 回读同一企业同一来源仅有一条记录，且其状态为在办。
func checkPERClaimRaceRows(t *testing.T, db *sql.DB) {
	t.Helper()
	var total, open int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*),count(*) FILTER (WHERE state='OPEN')
	 FROM hcm_per_claim WHERE tenant_id=$1 AND source_system=$2 AND source_kind=$3 AND source_key=$4`,
		1, "IMPORT", "ENTRY", "R1").Scan(&total, &open))
	// 总数与在办数都为 1，同时证明胜者已提交且败者没有残留。
	if total != 1 || open != 1 {
		t.Fatalf("回读来源共 %d 条，其中在办 %d 条，期望各为 1 条", total, open)
	}
}
