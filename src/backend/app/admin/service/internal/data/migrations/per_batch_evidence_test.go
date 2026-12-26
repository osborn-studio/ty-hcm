// 受理后的来源及导出内容必须可追溯，不能混用其他账套。
package migrations

import (
	"database/sql"
	"testing"
)

// batchDB 同账的导入和工资预检使用不同独立受理凭据。
func batchDB(t *testing.T) *sql.DB {
	t.Helper()
	db := perAuditDB(t)
	seedPERBatches(t, db)
	return db
}

// seedPERBatches 为不同目录版本装入相同合成事实，不改变原夹具顺序。
func seedPERBatches(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, batchRow+batchOne+`,(72,1,1,3,1,1,'PAYROLL',repeat('a',64),0,'{"version":1}',repeat('a',64),'RECEIVED',now()+interval '1 day')`)
}

// TestPERBatchStoreItems 同一来源位置唯一，错误资料只留受控引用与安全定位。
func TestPERBatchStoreItems(t *testing.T) {
	db := batchDB(t)
	const group = `INSERT INTO hcm_per_group(id,tenant_id,book_id,batch_id,group_key,digest,state) VALUES `
	mustExec(t, db, group+`(81,1,1,71,'one',repeat('a',64),'PENDING')`)
	expectState(t, db, group+`(82,1,2,71,'two',repeat('a',64),'PENDING')`, "23503")
	expectState(t, db, group+`(82,1,1,71,'one',repeat('a',64),'PENDING')`, "23505")
	// 修订号与原单须同时来自本账套。
	expectState(t, db, "UPDATE hcm_per_group SET case_id=1,revision_id=2,state='ACCEPTED',selected_at=now(),version=2 WHERE id=81", "23503")
	const row = `INSERT INTO hcm_per_item(id,tenant_id,book_id,group_id,source_system,source_kind,source_key,source_version,sheet_key,row_no,digest,data_ref,issues) VALUES `
	const item = `,1,1,81,'IMPORT','ENTRY','row-1','v1','sheet-1',2,repeat('a',64),'blob-row-1',`
	mustExec(t, db, row+"(91"+item+`'[{"column":2,"code":"MISSING","fix":"REQUIRED"}]')`)
	expectState(t, db, row+"(92"+item+`'[]')`, "23505")
	expectState(t, db, "UPDATE hcm_per_item SET issues='[]' WHERE id=91", "23514")
	expectState(t, db, row+`(93,1,1,81,'IMPORT','ENTRY','r','v1','one',9,repeat('a',64),'row-9','[{"raw":"private"}]')`, "23514")
}

// TestPERBatchStoreFiles 已签发文件不得更换内容或误挂另一账套。
func TestPERBatchStoreFiles(t *testing.T) {
	db := batchDB(t)
	const file = `INSERT INTO hcm_per_artifact(id,tenant_id,book_id,batch_id,kind,file_id,file_version,digest,manifest,state,archive_ref) VALUES `
	const data = `,72,'ROSTER',27,'v1',repeat('b',64),'{"version":1,"count":1}','ISSUED','archive-1')`
	mustExec(t, db, file+"(1,1,1"+data)
	expectState(t, db, file+"(2,1,2"+data, "23503")
	expectState(t, db, file+"(2,1,1"+data, "23505")
	expectState(t, db, "UPDATE hcm_per_artifact SET file_version='v2',version=version+1 WHERE id=1", "23514")
	expectState(t, db, "UPDATE hcm_per_artifact SET manifest='{}',version=version+1 WHERE id=1", "23514")
	expectState(t, db, "DELETE FROM hcm_per_artifact WHERE id=1", "23514")
}

// sliceRow 仅保留导出时的不可变行引用。
const sliceRow = `INSERT INTO hcm_per_slice(id,tenant_id,book_id,batch_id,ordinal,segment_id,segment_version,from_day,until_day,
 primary_book_id,basis_ids,source_ref,row_digest,snapshot_ref) VALUES `

// TestPERBatchStoreSlice 任职交集非空，引用的主账必须属于同一企业。
func TestPERBatchStoreSlice(t *testing.T) {
	db := batchDB(t)
	mustExec(t, db, perInsertBasis+perOriginalBasis)
	const data = `,41,1,'2028-02-01','2028-02-16',1,'[51]','revision-1',repeat('a',64),'snapshot-1')`
	mustExec(t, db, sliceRow+"(1,1,1,72,1"+data)
	expectState(t, db, sliceRow+"(2,1,1,72,2"+data, "23505")
	const start = `(2,1,1,72,2,41,1,'2028-02-01',`
	const end = `,'[51]','revision-1',repeat('a',64),'snapshot-2')`
	expectState(t, db, sliceRow+start+"'2028-02-01',1"+end, "23514")
	expectState(t, db, sliceRow+start+"'2028-02-10',3"+end, "23503")
	expectState(t, db, sliceRow+start+"'2028-02-20',1"+end, "23514")
	expectState(t, db, "UPDATE hcm_per_slice SET snapshot_ref='changed' WHERE id=1", "23514")
	// 员工后续更名不改变已签内容。
	mustExec(t, db, "UPDATE hcm_per_person SET display_name='变更姓名',version=version+1 WHERE id=11")
	var k string
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT snapshot_ref FROM hcm_per_slice WHERE id=1").Scan(&k))
	if k != "snapshot-1" {
		t.Fatal("签发内容漂移")
	}
}
