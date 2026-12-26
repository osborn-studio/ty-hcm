// 兼容期尚无正式档案时，办理记录仍要保留经办人与办理代次。
package migrations

import "testing"

// docket0004Insert 原单和引用测试共用相同的预发办理上下文。
const docket0004Insert = `INSERT INTO hcm_per_docket(tenant_id,book_id,case_id,root_case_id,revision_id,
 kind,subject_key,company_key,org_id,owner_member,owner_binding_id,stage,fill_mode,fill_epoch,allowed_fields,basis_digest,form)
 VALUES(1,1,1,1,1,'ENTRY','reg-1','company',11,1,1,'INIT','NONE',1,'[]',repeat('a',64),'{}')`

// TestPER0004Docket 预发单无人员与工作，默认第一代，重复登记同一原单被拒。
func TestPER0004Docket(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	mustExec(t, db, docket0004Insert)
	// 只登记草稿，绝不预建永久档案或填零编号。
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT person_id IS NULL AND employment_id IS NULL
 AND owner_epoch=1 AND match_epoch=1 AND version=1 AND NOT EXISTS(SELECT FROM hcm_per_person)
 FROM hcm_per_docket WHERE case_id=1`).Scan(&ok))
	if !ok {
		t.Fatal("预发单错误占用人员编号或办理代次不符")
	}
	expectState(t, db, docket0004Insert, "23505")
}

// TestPER0004Involvement 参与证据可沿原命令找到当时的经办绑定和委托人。
func TestPER0004Involvement(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	const row = `INSERT INTO hcm_per_involvement(tenant_id,book_id,case_id,revision_id,root_case_id,role_code,
 member_id,binding_id,actor_key,principal_key,command_id,role_binding_id,role_member_id,
 role_person_key,role_principal_key,owner_epoch,basis_digest) VALUES `
	const first = `(1,1,1,1,1,'TAKEOVER',1,1,'holder','proxy',1,2,2,'owner','delegate',2,repeat('d',64))`
	mustExec(t, db, row+first)
	// 同命令同一参与角色不可重复，换操作者也不能在同一代接手两次。
	expectState(t, db, row+first, "23505")
	expectState(t, db, row+`(1,1,1,1,1,'TAKEOVER',2,2,'other',NULL,1,1,1,'other',NULL,2,repeat('e',64))`, "23505")
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT owner_epoch=2 AND binding_id=1 AND role_binding_id=2 AND
 principal_key='proxy' AND role_principal_key='delegate' FROM hcm_per_involvement WHERE command_id=1`).Scan(&ok))
	if !ok {
		t.Fatal("参与证据不能还原实际办理绑定、代次与代理双方")
	}
}

// TestPER0004Exclusion 同企业未关闭排他键不可复占，关闭后保留原记录。
func TestPER0004Exclusion(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	const add = `INSERT INTO hcm_per_exclusion(tenant_id,subject_key,case_id,revision_id,kind,slot_key)
 VALUES(1,'reg-1',1,1,'ENTRY',repeat('b',64))`
	mustExec(t, db, add)
	expectState(t, db, add, "23505")
	// 已关闭的历史行与新的在办行并存。
	mustExec(t, db, "UPDATE hcm_per_exclusion SET closed_at=now(),version=version+1")
	mustExec(t, db, add)
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*)=2 AND count(closed_at)=1 AND max(version)=2 FROM hcm_per_exclusion`).Scan(&ok))
	if !ok {
		t.Fatal("关闭冲突时未保留原排他记录")
	}
}
