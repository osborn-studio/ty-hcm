// 单个直授来源只能有一个明确范围，授权时段半开，业务自然日两端都含。
package migrations

import "testing"

// TestDirectGrantValues 空范围、无效时段和不合法的授权属性必须被数据库拒绝。
func TestDirectGrantValues(t *testing.T) {
	db := directDB(t)
	expectState(t, db, `UPDATE hcm_direct_grant SET effect='ACCESS'`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET valid_until=valid_from`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET date_to=date_from-1`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET permission_id=0`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET menu_id=4294967296`, "23514")
	// 目录项、对象和适用条件不能靠默认值推断。
	expectState(t, db, `UPDATE hcm_direct_grant SET scope_kind='SELF'`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET scope_key=' '`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET object_id=' '`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET item_id=' '`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET source_version=' '`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET group_key=' '`, "23514")
	// 节点依赖流程动作，策略 JSON 不接受空引用。
	expectState(t, db, `UPDATE hcm_direct_grant SET node_code='confirm'`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET state_set='null'`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET field_policy='null'`, "23514")
	expectState(t, db, `UPDATE hcm_direct_grant SET ceiling='null'`, "23514")
}

// TestDirectGrantCoexist 一名成员可同时拥有多个独立授权和拒绝，撤回不连带更新其他来源。
func TestDirectGrantCoexist(t *testing.T) {
	db := directDB(t)
	seedDirectGrant(t, db)
	seedDirectGrant(t, db)
	mustExec(t, db, `UPDATE hcm_direct_grant SET effect='DENY' WHERE id=2;
 UPDATE hcm_direct_grant SET revoked_at=valid_from - interval '1 day',version=2 WHERE id=3`)
	// 刚好一天的业务区间合法，提前收回一个预约不改变另两份直授。
	orgInstall(t, db)
	var active, denied, closed int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
 count(*) FILTER (WHERE effect='ALLOW' AND revoked_at IS NULL AND version=1),
 count(*) FILTER (WHERE effect='DENY' AND revoked_at IS NULL AND version=1),
 count(*) FILTER (WHERE revoked_at<valid_from AND version=2)
 FROM hcm_direct_grant WHERE date_from=date_to AND binding_id=1`).Scan(&active, &denied, &closed))
	if active != 1 || denied != 1 || closed != 1 {
		t.Fatal("多份直授、独立拒绝或提前撤销状态丢失")
	}
}
