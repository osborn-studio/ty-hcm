// 汇合前只对独立合成库试装新增引用和池化规则，禁止提前开放正式写入。
package migrations

import (
	"testing"
)

// TestPER0004PoolBoundary 仅人事修订可建立未指定的池化待办，组织修订仍须指定人。
func TestPER0004PoolBoundary(t *testing.T) {
	db := per0004OrgTaskDB(t)
	mustExec(t, db, perDocketReferences)
	const add = `INSERT INTO hcm_task(tenant_id,book_id,revision_id,step_no,node_code,resolution,state,pool_mode) VALUES `
	expectState(t, db, add+"(1,1,41,1,'leader','{}','OPEN',true)", "23514")
	// 在另一原单的首修订上准备人事候选池，关闭默认模式仍必须满足旧指定语义。
	mustExec(t, db, "UPDATE hcm_case SET business_code='PER' WHERE id=42")
	expectState(t, db, add+"(1,1,42,1,'leader','{}','OPEN',false)", "23514")
	mustExec(t, db, add+"(1,1,42,1,'leader','{}','OPEN',true)")
	expectState(t, db, "UPDATE hcm_task SET assignee_member_id=2 WHERE revision_id=42", "23514")
	expectState(t, db, "UPDATE hcm_task SET state='APPROVED' WHERE revision_id=42", "23514")
}

// TestPER0004RegistrationReference 另一企业真实存在的账号或单据不能替代本企业的关联。
func TestPER0004RegistrationReference(t *testing.T) {
	db := orgDB(t)
	seedPER0004Registration(t, db)
	seedPER0004RegistrationCases(t, db)
	mustExec(t, db, perDocketReferences)
	cred := newPER0004RegistrationCredential(t, db)
	requirePER0004RegistrationScope(t, db)
	writePER0004InitialEntry(t, db, cred)
	// 新增其他企业目标后不能借同号登记越过企业边界。
	expectState(t, db, "UPDATE hcm_per_registration SET issue_book_id=2 WHERE id=10", "23503")
	expectState(t, db, "UPDATE hcm_per_entry_access SET registration_id=20 WHERE id=100", "23503")
	expectState(t, db, "UPDATE hcm_per_entry_access SET member_id=21,user_id=2 WHERE id=100", "23503")
	expectState(t, db, "UPDATE hcm_per_activation SET user_id=2 WHERE id=110", "23503")
}

// TestPER0004LedgerFacts 新办理记录和企业账号字段都须进入核验范围。
func TestPER0004LedgerFacts(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	verifyFlow(t, db)
	before := ledger0004Read(t, db)
	mustExec(t, db, docket0004Insert)
	ledger0004Changed(t, db, before)
}

// TestPER0004ReverseParticipants 自然人与原代理两条方向均须能够按企业账套回查。
func TestPER0004ReverseParticipants(t *testing.T) {
	requirePER0004ReverseIndexes(t, orgDB(t), []per0004ReverseIndexExpectation{
		{table: "hcm_per_involvement", columns: "tenant_id, book_id, actor_key"},
		{table: "hcm_per_involvement", columns: "tenant_id, book_id, principal_key"},
	})
}
