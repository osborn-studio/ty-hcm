// 只登记经核实的雇佣授权来源，不按平台账号自动归属角色。
package migrations

import (
	"database/sql"
	"testing"
)

// perAccessRow 三个来源表各自保存原有主键。
const perAccessRow = `INSERT INTO hcm_per_access_link
 (id,tenant_id,book_id,employment_id,kind,grant_row_id,command_id,proof_ref) VALUES `

// perAccessDB 准备同一企业内的三类授权，沿用平台原绑定与账套。
func perAccessDB(t *testing.T) *sql.DB {
	t.Helper()
	db := perAuditDB(t)
	mustExec(t, db, `INSERT INTO sys_users(id,tenant_id,username) VALUES(1,1,'user-1'),(2,1,'user-2');
 INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(11,1,1),(12,1,2);
 INSERT INTO hcm_assignment(id,tenant_id,book_id,role_id,membership_id,assigned_by,reason,valid_from,valid_until)
 VALUES(1,1,1,1,11,2,'A','2028-02-01','2028-03-01');
 INSERT INTO hcm_delegation(id,tenant_id,book_id,principal_member_id,delegate_member_id,principal_binding_id,
 delegate_binding_id,business_code,node_code,scope_spec,source_key,source_version,approved_ref,valid_from,valid_until)
 VALUES(1,1,1,11,12,1,2,'PER','approve','{}','O1','v1','AP','2028-02-01','2028-03-01')`)
	seedDirectGrant(t, db)
	return db
}

// TestPEREffectStoreAccess 账套二的命令即使合法，也不得登记账套一的授权。
func TestPEREffectStoreAccess(t *testing.T) {
	db := perAccessDB(t)
	for _, kind := range []string{"ASSIGNMENT", "DIRECT_GRANT", "DELEGATION"} {
		expectState(t, db, perAccessRow+"(1,1,2,31,'"+kind+"',1,2,'A')", "23503")
	}
	expectState(t, db, perAccessRow+"(1,1,1,31,'ASSIGNMENT',1,2,'A')", "23503")
	mustExec(t, db, perAccessRow+`(1,1,1,31,'ASSIGNMENT',1,1,'A'),(2,1,1,31,'DIRECT_GRANT',1,1,'B'),
 (3,1,1,31,'DELEGATION',1,1,'C')`)
	expectState(t, db, perAccessRow+"(4,1,1,31,'DELEGATION',1,1,'D')", "23505")
	expectState(t, db, "UPDATE hcm_per_access_link SET proof_ref='REWRITE' WHERE id=1", "23514")
	mustExec(t, db, "UPDATE hcm_per_access_link SET ended_at=now(),version=2 WHERE id=2 AND version=1")
	expectState(t, db, "UPDATE hcm_per_access_link SET ended_at=NULL,version=3 WHERE id=2", "23514")
	var active int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM hcm_per_access_link WHERE ended_at IS NULL").Scan(&active))
	// 结束直授关联不应影响该雇佣的其他独立授权。
	if active != 2 {
		t.Fatalf("预计两条仍有效，实际 %d", active)
	}
}
