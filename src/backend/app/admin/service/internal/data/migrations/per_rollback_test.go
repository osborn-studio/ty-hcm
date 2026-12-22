// 事务失败时序列、人员和原始归属一起回滚。
package migrations

import (
	"database/sql"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
)

// TestPERPersonStoreRollback 第一个写入成功后，第二次重复永久号导致事务失败。
func TestPERPersonStoreRollback(t *testing.T) {
	db := perRevisionDB(t)
	seedPERSeries(t, db)
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	number, err := lockPERNumber(t.Context(), tx)
	checkOK(t, err)
	checkOK(t, advancePERCounter(t.Context(), tx, number))
	// 前一行已经入事务，但下一行使用了相同的永久号。
	_, err = tx.ExecContext(t.Context(), perInsertPerson+`(11,1,1,1,'P1','0007','李雨','ACTIVE','E1')`)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), perInsertPerson+`(12,1,2,2,'P2','0007','叶青','ACTIVE','E2')`)
	var code interface{ SQLState() string }
	if !errors.As(err, &code) || code.SQLState() != "23505" {
		t.Fatal("未命中永久号唯一约束")
	}
	checkOK(t, tx.Rollback())
	verifyPERFailure(t, db)
}

// verifyPERFailure 通过事务外的查询确认没有遗留档案或跳号。
func verifyPERFailure(t *testing.T, db *sql.DB) {
	t.Helper()
	var intact bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT next_value=7 AND version=1 AND NOT EXISTS (SELECT FROM hcm_per_person)
        FROM hcm_per_counter WHERE tenant_id=1 AND series_key='permanent'`).Scan(&intact))
	if !intact {
		t.Fatal("失败后遗留人员或序列变动")
	}
}

// TestPERPersonStoreSeries 同企业跨账共用序列，格式迭代不得回退，不能用非编号规则发号。
func TestPERPersonStoreSeries(t *testing.T) {
	db := perRevisionDB(t)
	seedPERSeries(t, db)
	mustExec(t, db, `INSERT INTO hcm_per_policy
        (id,tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from)
        VALUES (82,1,'MATCH','match',1,'{"mode":"name"}','M',repeat('a',64),'2028-01-01'),
               (83,2,'NUMBER','permanent',1,'{"width":6}','N',repeat('b',64),'2028-01-01')`)
	// 类型错误、外租户和回退都不得被用来取得重复的号段。
	expectState(t, db, "UPDATE hcm_per_counter SET policy_id=82", "23514")
	expectState(t, db, "UPDATE hcm_per_counter SET policy_id=83", "23503")
	expectState(t, db, "UPDATE hcm_per_counter SET next_value=6", "23514")
	expectState(t, db, "DELETE FROM hcm_per_counter", "23514")
	expectState(t, db, "UPDATE hcm_per_policy SET kind='TEMPLATE' WHERE id=81", "23514")
}
