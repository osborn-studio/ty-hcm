// 验证状态迁移、授权失效、文件取件及不可逆归档。
package migrations

import (
	"strings"
	"testing"
)

// TestPERBatchStoreFreeze 拒绝没有租期的领取、被覆盖的快照及已经作废的重启。
func TestPERBatchStoreFreeze(t *testing.T) {
	db := batchDB(t)
	expectState(t, db, "UPDATE hcm_per_batch SET state='PROCESSING',version=2 WHERE id=71", "23514")
	expectState(t, db, "UPDATE hcm_per_batch SET state='CHECKING',lease_until=now()+interval '1 hour',version=2,criteria='{\"version\":1}' WHERE id=71", "23514")
	mustExec(t, db, "UPDATE hcm_per_batch SET state='PROCESSING',lease_until=now()+interval '1 hour',version=2 WHERE id=71")
	// 过期旧版本不能抢先标记完成。
	expectState(t, db, "UPDATE hcm_per_batch SET state='COMPLETED',finished_at=now(),lease_until=NULL,version=2 WHERE id=71", "23514")
	mustExec(t, db, "UPDATE hcm_per_batch SET state='COMPLETED',finished_at=now(),lease_until=NULL,version=3 WHERE id=71")
	expectState(t, db, "UPDATE hcm_per_batch SET state='RECEIVED',finished_at=NULL,version=4 WHERE id=71", "23514")
	expectState(t, db, batchRow+strings.Replace(batchOne, "(71,", "(73,", 1), "23505")
}

// TestPERBatchStoreForeign 错配绑定、企业、来源和受理条件不得建立业务联系。
func TestPERBatchStoreForeign(t *testing.T) {
	db := perAuditDB(t)
	expectState(t, db, batchRow+strings.Replace(batchOne, "1,1,'IMPORT'", "1,2,'IMPORT'", 1), "23503")
	expectState(t, db, batchRow+strings.Replace(batchOne, "(71,1,1,1,", "(71,2,3,1,", 1), "23503")
	expectState(t, db, batchRow+strings.Replace(batchOne, "template", "raw", 1), "23514")
	mustExec(t, db, batchRow+batchOne)
	// 受理组和错误行不可跨账引用。
	mustExec(t, db, `INSERT INTO hcm_per_group(id,tenant_id,book_id,batch_id,group_key,digest,state)
 VALUES(81,1,1,71,'group-1',repeat('a',64),'PENDING')`)
	expectState(t, db, `INSERT INTO hcm_per_item(id,tenant_id,book_id,group_id,source_system,source_kind,source_key,source_version,sheet_key,row_no,digest,data_ref,issues)
 VALUES(1,1,2,81,'IMPORT','ENTRY','row-1','v1','s',1,repeat('b',64),'f1','[]')`, "23503")
}

// TestPERBatchStoreArchive 签发后权限变化只关闭取件，保留已核准归档。
func TestPERBatchStoreArchive(t *testing.T) {
	db := batchDB(t)
	mustExec(t, db, `INSERT INTO hcm_per_artifact(id,tenant_id,book_id,batch_id,kind,file_id,file_version,digest,manifest,state,expires_at)
 VALUES(9,1,1,72,'ROSTER',21,'v1',repeat('b',64),'{"version":1,"count":1}','READY',now()+interval '1 day')`)
	mustExec(t, db, "UPDATE hcm_per_artifact SET state='ISSUED',archive_ref='signed',version=2 WHERE id=9")
	expectState(t, db, "UPDATE hcm_per_artifact SET state='INVALID',archive_ref='fake',version=3 WHERE id=9", "23514")
	mustExec(t, db, "UPDATE hcm_per_artifact SET state='INVALID',version=3 WHERE id=9")
	expectState(t, db, "UPDATE hcm_per_artifact SET state='READY',version=4 WHERE id=9", "23514")
	var ref string
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT archive_ref FROM hcm_per_artifact WHERE id=9").Scan(&ref))
	if ref != "signed" {
		t.Fatal("权限失效丢失归档")
	}
}
