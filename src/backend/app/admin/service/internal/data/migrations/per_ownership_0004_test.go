// 候选池、办理人和经办许可只认对应的原单、原代及实际账号。
package migrations

import (
	"database/sql"
	"testing"
)

// trial0004DB 预置两企业、原单、复核及不同账号的经办身份。
func trial0004DB(t *testing.T) *sql.DB {
	t.Helper()
	db := orgDB(t)
	seedPER0004Registration(t, db)
	seedPER0004RegistrationCases(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, review0004Trial)
	return db
}

// TestPER0004SameBookCase 同一企业同一账套的两张真实原单也不能换用登记。
func TestPER0004SameBookCase(t *testing.T) {
	db := trial0004DB(t)
	requirePER0004RegistrationScope(t, db)
	writePER0004InitialEntry(t, db, newPER0004RegistrationCredential(t, db))
	mustExec(t, db, `WITH added AS (INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES(101,1,1,'PER','second','company-a') RETURNING id)
 INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 SELECT id,1,1,id,1,31,31,'entry','v1','{}' FROM added`)
	expectState(t, db, "UPDATE hcm_per_entry_access SET case_id=101", "23503")
}

// TestPER0004TemplatePolicy 模板政策可以未选，已填则必须有本企业记录。
func TestPER0004TemplatePolicy(t *testing.T) {
	db := trial0004DB(t)
	requirePER0004RegistrationScope(t, db)
	expectState(t, db, "UPDATE hcm_per_registration SET template_id=99999", "23503")
}

// TestPER0004BindingOwner 另一企业的有效绑定不可与本企业成员拼接。
func TestPER0004BindingOwner(t *testing.T) {
	db := trial0004DB(t)
	expectState(t, db, "UPDATE hcm_per_review SET binding_id=32", "23503")
	expectState(t, db, "UPDATE hcm_per_review SET member_id=11", "23503")
}

// TestPER0004ReviewGeneration 目标实际代次必须相符，旧代关闭后仍能保留。
func TestPER0004ReviewGeneration(t *testing.T) {
	db := trial0004DB(t)
	const add = `INSERT INTO hcm_per_task_pool(tenant_id,book_id,review_id,generation,member_id,binding_id,actor_key,source_key,basis_digest)
 VALUES(1,1,45,$1,31,31,'hr','self',repeat('a',64))`
	requirePER0004SQLState(t, execPER0004(t, db, add, 2), "23503")
	checkOK(t, execPER0004(t, db, add, 1))
	// 合法换代允许保留旧代的关闭明细，旧代不得重新激活。
	mustExec(t, db, "UPDATE hcm_per_task_pool SET closed_at=now(); UPDATE hcm_per_review SET generation=2")
	checkOK(t, execPER0004(t, db, add, 2))
	expectState(t, db, "UPDATE hcm_per_task_pool SET closed_at=NULL WHERE generation=1", "23503")
}

// TestPER0004SecondChecker 复核人和代理人不能与独立复核的经办自然人重叠。
func TestPER0004SecondChecker(t *testing.T) {
	db := trial0004DB(t)
	const decide = `UPDATE hcm_per_review SET check_member_id=31,check_binding_id=31,check_command_id=100,
 state='APPROVED',verdict='PASS',decided_at=now(),check_actor_key='hr'`
	expectState(t, db, decide, "23514")
	expectState(t, db, decide+",actor_key='other',principal_key='hr'", "23514")
	expectState(t, db, decide+",actor_key='other',principal_key='third',check_principal_key='third'", "23514")
}

// TestPER0004DocketOwner 门店、实际参与人和经办人都须来自原企业，绑定不得互换。
func TestPER0004DocketOwner(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	seed0004Memberships(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, docket0004Insert)
	expectState(t, db, "UPDATE hcm_per_docket SET org_id=21", "23503")
	expectState(t, db, "UPDATE hcm_per_docket SET owner_member=2", "23503")
	// 成员和绑定分别存在，组合错误仍必须拒绝。
	mustExec(t, db, `INSERT INTO hcm_per_involvement(tenant_id,book_id,case_id,revision_id,root_case_id,role_code,
 member_id,binding_id,actor_key,command_id,role_binding_id,role_member_id,role_person_key,owner_epoch,basis_digest)
 VALUES(1,1,1,1,1,'TAKEOVER',1,1,'a',1,2,2,'b',1,repeat('a',64))`)
	expectState(t, db, "UPDATE hcm_per_involvement SET role_member_id=1", "23503")
	expectState(t, db, "UPDATE hcm_per_involvement SET member_id=2", "23503")
}

// seed0004Memberships 补齐既有组织夹具中仅以编号引用的合成用户、成员与绑定关系。
func seed0004Memberships(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO sys_users(id,tenant_id,username) VALUES(1,1,'alpha'),(2,1,'beta');
 INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(1,1,1),(2,1,2)`)
}

// TestPER0004TaskGeneration 新分派必须来自任务当前代次。
func TestPER0004TaskGeneration(t *testing.T) {
	db := trial0004DB(t)
	mustExec(t, db, `INSERT INTO hcm_task(id,tenant_id,book_id,revision_id,step_no,node_code,state,resolution,pool_mode)
 VALUES(44,1,1,100,1,'hr','OPEN','{}',true)`)
	const add = `INSERT INTO hcm_per_task_pool(tenant_id,book_id,task_id,generation,member_id,binding_id,actor_key,source_key,basis_digest)
 VALUES(1,1,44,$1,31,31,'hr','self',repeat('a',64))`
	requirePER0004SQLState(t, execPER0004(t, db, add, 2), "23503")
	checkOK(t, execPER0004(t, db, add, 1))
	expectState(t, db, "UPDATE hcm_per_task_pool SET binding_id=32", "23503")
}
