// 人员按企业唯一。经办账套只证明办理来源，不是人员编号域。
package migrations

import (
	"database/sql"
	"testing"
)

// perRevisionDB 预置同企业两账套和外企业一账套，沿用原审批单及修订。
func perRevisionDB(t *testing.T) *sql.DB {
	t.Helper()
	db := orgDB(t)
	seedPERRevisions(t, db)
	return db
}

// seedPERRevisions 为不同目录版本装入相同合成事实，不改变原夹具顺序。
func seedPERRevisions(t *testing.T, db *sql.DB) {
	t.Helper()
	seedBook(t, db)
	// 原单与当前修订互相引用，必须一次提交。
	mustExec(t, db, `BEGIN;
    INSERT INTO hcm_tenant_guard(tenant_id) VALUES (1),(2) ON CONFLICT DO NOTHING;
    INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
    VALUES (1,1,1,'PER','A','one'),(2,1,2,'PER','B','two'),(3,2,3,'PER','C','other');
    INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
    VALUES (1,1,1,1,1,1,1,'entry','v1','{}'),(2,1,2,2,1,1,1,'entry','v1','{}'),(3,2,3,3,1,2,2,'entry','v1','{}');
    COMMIT;`)
}

// perInsertPerson 只使用合成姓名和人事凭据，不读取平台人员资料。
const perInsertPerson = `INSERT INTO hcm_per_person
  (id,tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref) VALUES `

// perPeople 两家企业可以合法持有相同的号码和人员键。
func perPeople(t *testing.T) *sql.DB {
	t.Helper()
	db := perRevisionDB(t)
	seedPERPeople(t, db)
	return db
}

// seedPERPeople 为不同目录版本装入相同合成事实，不改变原夹具顺序。
func seedPERPeople(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, perInsertPerson+`(11,1,1,1,'P1','0007','李雨','ACTIVE','E1'),
    (12,1,2,2,'P2','0008','叶青','ACTIVE','E2'),(21,2,3,3,'P1','0007','许然','ACTIVE','E3')`)
}

// TestPERPersonStorePerson 永久号和稳定键不得因切换账套而失去企业级唯一性。
func TestPERPersonStorePerson(t *testing.T) {
	db := perPeople(t)
	expectState(t, db, perInsertPerson+`(13,1,2,2,'P3','0007','乔松','ACTIVE','E')`, "23505")
	expectState(t, db, perInsertPerson+`(13,1,2,2,'P1','0009','乔松','ACTIVE','E')`, "23505")
	// 另一账套或另一企业修订都不是该经办账套的依据。
	expectState(t, db, perInsertPerson+`(13,1,1,2,'P3','0009','乔松','ACTIVE','E')`, "23503")
	expectState(t, db, perInsertPerson+`(13,1,3,3,'P3','0009','乔松','ACTIVE','E')`, "23503")
	expectState(t, db, "UPDATE hcm_per_person SET person_no=' ' WHERE id=11", "23514")
	expectState(t, db, "UPDATE hcm_per_person SET proof_ref='' WHERE id=11", "23514")
	expectState(t, db, "UPDATE hcm_per_person SET person_no='9999' WHERE id=11", "23514")
	expectState(t, db, "DELETE FROM hcm_per_person WHERE id=11", "23514")
}
