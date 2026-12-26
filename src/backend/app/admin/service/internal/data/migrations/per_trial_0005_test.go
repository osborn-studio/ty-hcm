// 兼容期只在合成模式试装约束，真实启动仍使用版本 0010。
package migrations

import (
	"database/sql"
	_ "embed"
	"testing"
)

// materialReferences 只在试装测试中载入。
//
//go:embed per_material_references.sql
var materialReferences string

// materialTrialDB 将旧约束和业务样本置于同一独立模式。
func materialTrialDB(t *testing.T) *sql.DB {
	db := batchDB(t)
	seed0004Memberships(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, materialReferences)
	mustExec(t, db, materialReferences)
	seedPurposes5(t, db)
	return db
}

// TestPER0005ProfilePeriod 同一人同项相接合法，重叠必须排斥。
func TestPER0005ProfilePeriod(t *testing.T) {
	db := materialTrialDB(t)
	const q = `UPDATE hcm_per_profile SET active_until=active_until+interval '1 second' WHERE id=$1`
	requirePER0004SQLState(t, execPER0004(t, db, q, 1), "23P01")
}

// TestPER0005SecretStorage 清除前只接受一种载体，清除后没有可读载体。
func TestPER0005SecretStorage(t *testing.T) {
	db := materialTrialDB(t)
	const cipher = `UPDATE hcm_per_secret SET cipher=$1 WHERE id=1`
	requirePER0004SQLState(t, execPER0004(t, db, cipher, []byte{1}), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_secret SET object_key=NULL WHERE id=$1`, 1), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_secret SET person_id=NULL WHERE id=$1`, 1), "23514")
	// 已清对象无法重新附加密文，其他资料仍可由内联密文承载。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_secret SET cipher=$1,object_key=NULL WHERE id=2`, []byte{2}))
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_secret SET object_key=NULL,purged_at=now(),erase_state=$1 WHERE id=1`, "PURGED"))
	requirePER0004SQLState(t, execPER0004(t, db, cipher, []byte{1}), "23514")
}

// TestPER0005ImportScope 业务账套可与来源账套不同，批次、组和行必须同源。
func TestPER0005ImportScope(t *testing.T) {
	db := materialTrialDB(t)
	seedHistoricFiles5(t, db)
	const ins = `INSERT INTO hcm_per_import_line(tenant_id,attempt_key,subject_key,company_key,batch_id,group_id,item_id,row_no,book_id,source_book_id,state)
 VALUES(1,$1,$2,$3,71,75,91,2,2,1,$4)`
	checkOK(t, execPER0004(t, db, ins, "first", "p-11", "company", "REVIEW"))
	// 同账套的另一个批次也不属于当前来源组。
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_import_line SET batch_id=$1`, 72), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_import_line SET source_book_id=$1`, 2), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_import_line SET book_id=$1`, 3), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_import_line SET revision_id=$1,case_id=$2`, 1, 2), "23503")
	verifyHistoricFiles5(t, db)
}

// TestPER0005PolicyScope 公司级空范围只能有一个有效策略，组织和身份都必须属于本企业。
func TestPER0005PolicyScope(t *testing.T) {
	db := materialTrialDB(t)
	const ins = `INSERT INTO hcm_per_field_policy(tenant_id,company_key,org_id,edition,mode,matrix,member_id,binding_id,actor_key,command_id)
 VALUES(1,$1,$2,$3,'SEPARATE','{"version":1}',1,1,'writer',1)`
	checkOK(t, execPER0004(t, db, ins, "one", nil, 1))
	requirePER0004SQLState(t, execPER0004(t, db, ins, "one", nil, 2), "23505")
	// 其他公司的门店和同企业不同账号绑定不能混用。
	requirePER0004SQLState(t, execPER0004(t, db, ins, "one", 21, 1), "23503")
	checkOK(t, execPER0004(t, db, ins, "one", 11, 1))
	requirePER0004SQLState(t, execPER0004(t, db, ins, "one", 11, 2), "23505")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_field_policy SET binding_id=$1 WHERE org_id IS NULL`, 2), "23503")
	// 旧策略撤销后可以续版，历史版不得重用。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_field_policy SET ended_at=now() WHERE company_key=$1`, "one"))
	requirePER0004SQLState(t, execPER0004(t, db, ins, "one", nil, 1), "23505")
	checkOK(t, execPER0004(t, db, ins, "one", nil, 2))
}

// TestPER0005MaterialScope 核对原件与个人用途不得错配或借用另一企业资料。
func TestPER0005MaterialScope(t *testing.T) {
	db := materialTrialDB(t)
	const ins = `INSERT INTO hcm_per_retention(tenant_id,secret_id,book_id,subject_key,profile_id,scope_key,from_at,state)
 VALUES(1,$1,$2,'p-11',$3,'job',now(),'OPEN')`
	checkOK(t, execPER0004(t, db, ins, 1, 1, 1))
	// 第四份密文和资料属于另一人，且第三账套属于另一企业。
	requirePER0004SQLState(t, execPER0004(t, db, ins, 4, 1, 1), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, ins, 2, 3, 2), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_profile SET secret_id=$1 WHERE id=2`, 4), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_secret SET person_id=$1 WHERE id=2`, 21), "23503")
	// 清空备注不能又带密文。
	const note = `INSERT INTO hcm_per_note(tenant_id,employment_id,edition,secret_id,cleared,member_id,binding_id,actor_key,command_id)
 VALUES(1,31,$1,$2,$3,1,1,'writer',1)`
	requirePER0004SQLState(t, execPER0004(t, db, note, 1, 1, true), "23514")
	checkOK(t, execPER0004(t, db, note, 1, 1, false))
	checkOK(t, execPER0004(t, db, note, 2, nil, true))
}

// TestPER0005ViewProof 读原件必须保留当时的查阅依据，不可错配原件或重写历史。
func TestPER0005ViewProof(t *testing.T) {
	db := materialTrialDB(t)
	const asset = `INSERT INTO hcm_per_asset(id,tenant_id,secret_id,category,seq,edition,field_set,size_bytes,first_at)
 VALUES(90,1,1,'ID',1,1,'{"version":1}',64,now())`
	checkOK(t, execPER0004(t, db, asset))
	const read = `INSERT INTO hcm_per_view_log(tenant_id,book_id,user_id,binding_id,purpose,field_code,secret_id,
 trace_key,scope_digest,asset_id,read_key,phase,owner_epoch)
 VALUES(1,1,1,1,$1,'ID',$2,'trace',repeat('a',64),90,$3,'GRANTED',$4)`
	checkOK(t, execPER0004(t, db, read, "OWNER", 1, "ok", 1))
	// 有外键但不是该件密文，仍然拒绝。
	requirePER0004SQLState(t, execPER0004(t, db, read, "OWNER", 2, "mismatch", 1), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, read, "OWNER", 1, "missing", nil), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, read, "APPROVAL", 1, "task", nil), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, read, "NAME", 1, "candidate", nil), "23514")
	// 追加记录不可覆盖或删除。
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_view_log SET phase=$1`, "READ"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, `DELETE FROM hcm_per_view_log WHERE read_key=$1`, "ok"), "23514")
}

// TestPER0005OwnerContinuity 业务来源仍在也不能解除原人员归属并借给另一人。
func TestPER0005OwnerContinuity(t *testing.T) {
	db := materialTrialDB(t)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_secret SET command_id=$1 WHERE id=1`, 1))
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_secret SET person_id=NULL WHERE id=$1`, 1), "23503")
	// 无正式人员的原单可先封存，后续首次连接资料时只能关联同一人。
	const pending = `INSERT INTO hcm_per_secret(id,tenant_id,uid,item,case_id,object_key,key_version,digest)
 VALUES(5,1,'pending','PHONE',$1,'sealed-pending',1,repeat('a',64))`
	checkOK(t, execPER0004(t, db, pending, 1))
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_profile SET secret_id=$1 WHERE id=3`, 5))
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_profile SET secret_id=$1 WHERE id=4`, 5), "23503")
	// 查阅凭据不可在另一人名下确认同一密文。
	const read = `INSERT INTO hcm_per_view_log(tenant_id,book_id,user_id,binding_id,purpose,person_id,field_code,secret_id,
 trace_key,scope_digest,read_key,phase,owner_epoch)
 VALUES(1,1,1,1,'OWNER',$1,'PHONE',$2,'trace',repeat('a',64),'other','GRANTED',1)`
	requirePER0004SQLState(t, execPER0004(t, db, read, 12, 1), "23503")
	requirePER0004SQLState(t, execPER0004(t, db, read, 12, 5), "23503")
}

// TestPER0005UploadCommand 账套级上传不能挪用另一账套已有命令。
func TestPER0005UploadCommand(t *testing.T) {
	db := materialTrialDB(t)
	const add = `INSERT INTO hcm_per_upload(id,tenant_id,book_id,member_id,binding_id,actor_key,command_id,
 root_id,attempt,target_key,first_at,deadline,expected_digest,state)
 VALUES(20,1,1,1,1,'writer',$1,20,1,'intent',now(),now()+interval '1 hour',repeat('a',64),'RECEIVING')`
	requirePER0004SQLState(t, execPER0004(t, db, add, 2), "23503")
	checkOK(t, execPER0004(t, db, add, 1))
	// 上传存在也不能在另一账套下挂分块。
	const part = `INSERT INTO hcm_per_part(tenant_id,book_id,upload_id,ordinal,object_key,digest,size_bytes,state)
 VALUES(1,$1,20,1,'temp',repeat('b',64),10,'READY')`
	requirePER0004SQLState(t, execPER0004(t, db, part, 2), "23503")
	checkOK(t, execPER0004(t, db, part, 1))
}
