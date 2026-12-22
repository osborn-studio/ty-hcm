// 对既有账套模拟升级失败、修复重入与并发受理。
package migrations

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// TestPERBatchStoreRepair 约束后段失败必须撤回同轮已安装的前段约束。
func TestPERBatchStoreRepair(t *testing.T) {
	db := batchDB(t)
	mustExec(t, db, `ALTER TABLE hcm_per_batch DROP CONSTRAINT fk_per_batch_command;
 ALTER TABLE hcm_per_item DROP CONSTRAINT ck_per_item;
 INSERT INTO hcm_per_group(id,tenant_id,book_id,batch_id,group_key,digest,state) VALUES(81,1,1,71,'g',repeat('a',64),'PENDING');
 INSERT INTO hcm_per_item(id,tenant_id,book_id,group_id,source_system,source_kind,source_key,source_version,sheet_key,row_no,digest,data_ref,issues)
 VALUES (83,1,1,81,'IMPORT','ENTRY','k','v','s',0,repeat('b',64),'bad-ref','[]')`)
	err := Apply(t.Context(), db)
	var code interface{ SQLState() string }
	if !errors.As(err, &code) || code.SQLState() != "23514" {
		t.Fatal("异常数据未阻断", err)
	}
	checkFailedMigration(t, db)
	// 只在隔离演练库修正原先损坏的行号。
	mustExec(t, db, `ALTER TABLE hcm_per_item DISABLE TRIGGER tr_per_item_history;
 UPDATE hcm_per_item SET row_no=1 WHERE id=83;ALTER TABLE hcm_per_item ENABLE TRIGGER tr_per_item_history`)
	checkOK(t, Apply(t.Context(), db))
	checkOK(t, Apply(t.Context(), db))
	checkBatchSchema(t, db)
}

// checkFailedMigration 约束不得残留，原业务行不能丢失。
func checkFailedMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT NOT EXISTS(SELECT FROM pg_constraint WHERE
 conrelid='hcm_per_batch'::regclass AND conname='fk_per_batch_command')
 AND EXISTS(SELECT FROM hcm_per_item WHERE id=83 AND row_no=0)
 AND (SELECT count(*) FROM hcm_per_batch)=2`).Scan(&ok))
	if !ok {
		t.Fatal("升级未整体回滚")
	}
}

// TestPERBatchStoreRace 两个独立受理尝试同时占用同一范围时恰有一次写入。
func TestPERBatchStoreRace(t *testing.T) {
	db := perAuditDB(t)
	other := strings.Replace(batchOne, "(71,1,1,1,", "(73,1,1,3,", 1)
	start := make(chan struct{})
	results := make(chan error, 2)
	ctx := t.Context()
	for _, row := range []string{batchOne, other} {
		go func() { <-start; _, err := db.ExecContext(ctx, batchRow+row); results <- err }()
	}
	close(start)
	// 必须收齐双方响应再断言唯一冲突。
	left, right := <-results, <-results
	if left == nil {
		left, right = right, left
	}
	var code interface{ SQLState() string }
	if right != nil || !errors.As(left, &code) || code.SQLState() != "23505" {
		t.Fatal("并发未收敛", left, right)
	}
}
