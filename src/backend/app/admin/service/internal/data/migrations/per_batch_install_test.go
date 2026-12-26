// 逐项回读独立安装与旧组织升级结果。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPERBatchStoreInstall 全量空库和升级路径都必须可重复安装。
func TestPERBatchStoreInstall(t *testing.T) {
	t.Run("空库", func(t *testing.T) {
		db := isolatedDB(t)
		orgInstall(t, db)
		orgInstall(t, db)
		checkBatchSchema(t, db)
	})
	// 原有数据副本单独核实。
	t.Run("升级", func(t *testing.T) {
		db := legacyPeopleDB(t)
		orgInstall(t, db)
		orgInstall(t, db)
		verifyPriorPeople(t, db)
		checkBatchSchema(t, db)
	})
}

// checkBatchSchema 核验当前模式的总数以及每个新增表的业务索引与约束。
func checkBatchSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	checkPERTableNames(t, db)
	var tables, indexes, guards int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
 (SELECT count(*) FROM pg_tables WHERE schemaname=current_schema() AND tablename LIKE 'hcm\_per\_%'),
 (SELECT count(*) FROM pg_indexes WHERE schemaname=current_schema() AND indexname IN
 ('ux_per_batch_command','ux_per_batch_active','ix_per_batch_owner','ux_per_group_key','ix_per_group_state','ux_per_item_row','ix_per_item_source',
 'ux_per_artifact_file','ix_per_artifact_state','ux_per_slice_ordinal','ux_per_slice_span','ix_per_slice_segment')),
 (SELECT count(*) FROM pg_constraint WHERE connamespace=current_schema()::regnamespace AND convalidated AND conname IN
 ('ck_per_batch','ck_per_group','ck_per_item','ck_per_artifact','ck_per_slice','fk_per_batch_command','fk_per_batch_binding',
 'fk_per_group_batch','fk_per_group_case','fk_per_group_revision','fk_per_item_group','fk_per_artifact_batch','fk_per_slice_batch','fk_per_slice_segment','fk_per_slice_book'))`).Scan(&tables, &indexes, &guards))
	// 不接受数量缺失。
	if tables != 20+9+14+9+8 || indexes != 12 || guards != 15 {
		t.Fatal("人事表、专项索引或约束缺失", tables, indexes, guards)
	}
}

// batchRow 每份受理冻结输入、权限范围、版本和原绑定。
const batchRow = `INSERT INTO hcm_per_batch(id,tenant_id,book_id,command_id,owner_id,binding_id,kind,scope_digest,
 snapshot_version,criteria,digest,state,expires_at) VALUES `

// batchOne 已受理的同账套导入。
const batchOne = `(71,1,1,1,1,1,'IMPORT',repeat('a',64),1,'{"version":1,"template":"t1"}',repeat('a',64),'RECEIVED',now()+interval '1 day')`

// TestPERBatchStoreScope 不得换请求号占用同一范围或跨账套拼接命令。
func TestPERBatchStoreScope(t *testing.T) {
	db := perAuditDB(t)
	mustExec(t, db, batchRow+batchOne)
	const more = `,1,1,'IMPORT',repeat('a',64),1,'{"version":1}',repeat('a',64),'RECEIVED',now()+interval '1 day')`
	expectState(t, db, batchRow+"(72,1,1,3"+more, "23505")
	expectState(t, db, batchRow+"(73,1,2,3"+more, "23503")
	// 同企业不同账套可各自持有独立范围。
	mustExec(t, db, batchRow+"(74,1,2,2"+more)
	expectState(t, db, "UPDATE hcm_per_batch SET snapshot_version=9,version=version+1 WHERE id=71", "23514")
	expectState(t, db, "DELETE FROM hcm_per_batch WHERE id=71", "23514")
}
