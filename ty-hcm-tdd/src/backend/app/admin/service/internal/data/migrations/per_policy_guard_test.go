// 人事规则只接受已开通企业的有效核准引用和非空配置。
package migrations

import "testing"

// TestPERPersonStorePolicyGuard 检验越界企业、伪造规则类型、错误配置与无效期间。
func TestPERPersonStorePolicyGuard(t *testing.T) {
	db := orgDB(t)
	mustExec(t, db, "INSERT INTO hcm_tenant_guard(tenant_id) VALUES(1) ON CONFLICT DO NOTHING")
	const insert = `INSERT INTO hcm_per_policy
     (tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,valid_until) VALUES `
	// 外租户和未开通企业不可借用当前企业规则。
	expectState(t, db, insert+`(33,'NUMBER','N',1,'{"width":6}','A',repeat('a',64),'2028-01-01',NULL)`, "23503")
	// 对同一基准版本逐项核对无效输入。
	mustExec(t, db, insert+`(1,'NUMBER','N',1,'{"width":6}','A',repeat('a',64),'2028-01-01',NULL)`)
	expectState(t, db, "UPDATE hcm_per_policy SET kind='UNKNOWN'", "23514")
	expectState(t, db, "UPDATE hcm_per_policy SET revision_no=0", "23514")
	expectState(t, db, "UPDATE hcm_per_policy SET approval_ref='   '", "23514")
	expectState(t, db, "UPDATE hcm_per_policy SET valid_until=valid_from", "23514")
	expectState(t, db, "UPDATE hcm_per_policy SET spec='[]'", "23514")
	expectState(t, db, `UPDATE hcm_per_policy SET spec='{"script":"test"}'`, "23514")
	expectState(t, db, `UPDATE hcm_per_policy SET spec='{"limits":{"password":"demo"}}'`, "23514")
}
