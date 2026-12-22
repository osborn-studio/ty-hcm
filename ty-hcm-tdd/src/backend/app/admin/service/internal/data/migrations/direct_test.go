// 个人直授仅在本机隔离 PostgreSQL 的随机模式验证。
package migrations

import (
	"database/sql"
	"testing"
)

// directDB 以两个企业和三个账号核对身份隔离，不为个人直授创建角色分配。
func directDB(t *testing.T) *sql.DB {
	t.Helper()
	db := isolatedDB(t)
	orgInstall(t, db)
	seedBook(t, db)
	// 同一企业的两个用户也不能替换对方成员或绑定。
	mustExec(t, db, `INSERT INTO sys_users (id,tenant_id,username)
 VALUES (1,1,'user-1'),(2,1,'user-2'),(3,2,'user-3');
 INSERT INTO sys_memberships (id,tenant_id,user_id)
 VALUES (11,1,1),(12,1,2),(13,2,3)`)
	seedDirectGrant(t, db)
	return db
}

// seedDirectGrant 每条直授独立覆盖一个对象，时间区间与适用业务日分开。
func seedDirectGrant(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hcm_direct_grant
 (tenant_id,book_id,user_id,membership_id,binding_id,assigned_by,
 item_id,object_id,source_version,scope_kind,scope_key,date_from,date_to,
 valid_from,valid_until,permission_id,menu_id,menu_enabled,effect,
 resource_code,action_code,field_policy,state_set,ceiling,reason) VALUES
 (1,1,1,11,1,2,'attendance','shop-a','rev1','STORE','22','2028-05-01','2028-05-01',
 '2028-04-30 16:00Z','2028-05-01 16:00Z',8,9,true,'ALLOW',
 'attendance','read','{}','["STATELESS"]','[{"kind":"STORE","key":"22","group":"","source":"rev1"}]','合成核准')`)
}

// TestDirectGrantLinks 外键核对企业、账套、账号、成员、绑定和授予人，重复迁移也不能放宽。
func TestDirectGrantLinks(t *testing.T) {
	db := directDB(t)
	expectState(t, db, `UPDATE hcm_direct_grant SET book_id=3`, "23503")
	expectState(t, db, `UPDATE hcm_direct_grant SET membership_id=12`, "23503")
	expectState(t, db, `UPDATE hcm_direct_grant SET membership_id=13`, "23503")
	expectState(t, db, `UPDATE hcm_direct_grant SET binding_id=2`, "23503")
	expectState(t, db, `UPDATE hcm_direct_grant SET binding_id=99`, "23503")
	// 授予、撤回及人员身份的关联也受企业隔离。
	expectState(t, db, `UPDATE hcm_direct_grant SET assigned_by=3`, "23503")
	expectState(t, db, `UPDATE hcm_direct_grant SET revoked_by=3,revoked_at=valid_from,revoke_reason='收回'`, "23503")
	expectState(t, db, `UPDATE sys_users SET tenant_id=2 WHERE id=1`, "23503")
	orgInstall(t, db)
	expectState(t, db, `DELETE FROM sys_memberships WHERE id=11`, "23503")
	expectState(t, db, `DELETE FROM hcm_person_binding WHERE id=1`, "23503")
	expectState(t, db, `DELETE FROM sys_users WHERE id=2`, "23503")
}
