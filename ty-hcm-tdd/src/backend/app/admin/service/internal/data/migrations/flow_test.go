// 审批和事件约束的 PostgreSQL 隔离验证。
package migrations

import (
	"database/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
)

// verifyFlow 比较同一原单的修订唯一性和跨账套关联。
func verifyFlow(t *testing.T, db *sql.DB) {
	mustExec(t, db, `BEGIN;
 INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES (1,1,1,'request','A','company'),(2,1,1,'request','B','company');
 INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 VALUES(1,1,1,1,1,1,1,'request','v1','{}'),(2,1,1,2,1,2,2,'request','v1','{}');COMMIT;`)
	const rev = `INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,
 owner_binding_id,form_key,form_version,payload,previous_id) VALUES `
	expectState(t, db, rev+"(3,1,1,1,1,2,2,'request','v1','{}',NULL)", "23505")
	expectState(t, db, rev+"(4,1,1,1,2,2,2,'request','v1','{}',2)", "23503")
	expectState(t, db, rev+"(5,1,2,1,1,2,2,'request','v1','{}',NULL)", "23503")
	verifyExecution(t, db)
	verifyCommands(t, db)
}

// verifyExecution 一个节点只有一个活动任务，同一指令和有效业务键只能落一次。
func verifyExecution(t *testing.T, db *sql.DB) {
	const task = `INSERT INTO hcm_task(tenant_id,book_id,revision_id,step_no,generation,node_code,resolution,state)
 VALUES `
	mustExec(t, db, task+"(1,1,1,1,1,'leader','{}','BLOCKED')")
	expectState(t, db, task+"(1,1,1,1,2,'leader','{}','BLOCKED')", "23505")
	const action = `INSERT INTO hcm_execution(tenant_id,book_id,initiator_binding_id,executor_key,due_at,
 owner_member_id,handler_code,input_digest,revision_id,instruction_key,effect_key) VALUES
 (1,1,2,'worker',now(),2,'test',repeat('a',64),`
	mustExec(t, db, action+"1,'request','effect')")
	expectState(t, db, action+"2,'request','another')", "23505")
	expectState(t, db, action+"2,'another','effect')", "23505")
	expectState(t, db, "UPDATE hcm_execution SET state='APPLIED'", "23514")
}

// verifyCommands 企业级无账套请求也必须防重，审计可回查，失败时主事务回滚。
func verifyCommands(t *testing.T, db *sql.DB) {
	const cmd = `INSERT INTO hcm_command(id,tenant_id,actor_key,action_code,object_key,
 request_key,request_digest,trace_id,outcome,result_ref) VALUES `
	const payload = `,1,'user','create','case','request',repeat('b',64),'trace','COMPLETED','case1')`
	mustExec(t, db, cmd+"(1"+payload)
	expectState(t, db, cmd+"(2"+payload, "23505")
	mustExec(t, db, `INSERT INTO hcm_event(tenant_id,command_id,trace_id,object_key,
 event_code,actor_key,outcome,details,previous_version,new_version) VALUES
 (1,1,'trace','case','edit','user','OK','{}',1,2),(1,1,'trace','case','edit','user','OK','{}',2,3)`)
	var cnt int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM hcm_event WHERE trace_id='trace' AND new_version=previous_version+1").Scan(&cnt))
	if cnt != 2 {
		t.Fatal("事件修订数不符")
	}
	verifyRollback(t, db)
}

// verifyRollback 故障注入，验证业务写入和事件写入同事务失败。
func verifyRollback(t *testing.T, db *sql.DB) {
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	_, err = tx.ExecContext(t.Context(), "UPDATE hcm_case SET version=2 WHERE id=1 AND version=1")
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), "INSERT INTO hcm_event(tenant_id) VALUES(1)")
	if err == nil {
		t.Fatal("缺少必填审计字段不能成功")
	}
	checkOK(t, tx.Rollback())
	var version int64
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT version FROM hcm_case WHERE id=1").Scan(&version))
	if version != 1 {
		t.Fatal("审计失败仍提交了原单版本")
	}
}
