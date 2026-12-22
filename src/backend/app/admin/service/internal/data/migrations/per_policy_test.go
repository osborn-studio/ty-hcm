// 人员编号规则在真实 PostgreSQL 隔离模式中核对企业范围与有效期。
package migrations

import "testing"

// TestPERPersonStorePolicy 验证同企业同规则区间排他，相邻区间及跨企业同号可共存。
func TestPERPersonStorePolicy(t *testing.T) {
	db := orgDB(t)
	seedBook(t, db)
	mustExec(t, db, `INSERT INTO hcm_tenant_guard(tenant_id) VALUES (1),(2) ON CONFLICT DO NOTHING`)
	const policy = `INSERT INTO hcm_per_policy
 (tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,valid_until) VALUES `
	// 两个连续版本精确交接，另一企业可复用相同规则号。
	mustExec(t, db, policy+`(1,'NUMBER','permanent',1,'{"prefix":"P","width":6}','approval-1',repeat('a',64),'2028-01-01','2028-02-01'),
 (1,'NUMBER','permanent',2,'{"prefix":"P","width":6}','approval-2',repeat('a',64),'2028-02-01',NULL),
 (2,'NUMBER','permanent',1,'{"prefix":"P","width":6}','approval-3',repeat('a',64),'2028-01-01',NULL)`)
	// 同企业第三版本与既有有效期重叠时必须由排他约束拒绝。
	expectState(t, db, policy+`(1,'NUMBER','permanent',3,'{"prefix":"P","width":6}','approval-4',repeat('a',64),'2028-01-15','2028-03-01')`, "23P01")
}
