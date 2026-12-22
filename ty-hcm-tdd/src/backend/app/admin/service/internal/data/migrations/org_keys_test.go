// PostgreSQL 真实类型和 Ent 平台键宽度分开核对。
package migrations

import (
	"testing"
)

// TestOrgVersionKeys 验证原树列和历史列在隔离库的真实 PostgreSQL 类型。
func TestOrgVersionKeys(t *testing.T) {
	db := orgDB(t)
	var unitID, tenantID, versionOrg, versionTenant string
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT pg_typeof(o.id),pg_typeof(o.tenant_id),
 pg_typeof(v.org_id),pg_typeof(v.tenant_id) FROM sys_org_units o JOIN hcm_org_version v
 ON (o.tenant_id,o.id)=(v.tenant_id,v.org_id) WHERE o.id=11`).Scan(&unitID, &tenantID, &versionOrg, &versionTenant))
	t.Logf("sys_org_units id=%s tenant_id=%s，hcm_org_version org_id=%s tenant_id=%s", unitID, tenantID, versionOrg, versionTenant)
	if versionOrg != "bigint" || versionTenant != "bigint" {
		t.Fatal("组织版本的平台编号列应为 bigint")
	}
	// 确保命名的唯一索引和查询索引安装到当前模式。
	var n int
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_indexes
 WHERE schemaname=current_schema() AND tablename='hcm_org_version'
 AND indexname IN ('ux_hcm_org_version_day','ux_hcm_org_version_approval','ix_hcm_org_version_due')`).Scan(&n))
	if n != 3 {
		t.Fatal("生效日、核准号或预约检索索引缺失")
	}
}
