// 组织层级变更不能用另一企业或未预留的稳定编号。
package migrations

import "testing"

// TestOrgVersionLinks 不新建第二棵组织树，版本、上级及承接方均须引用原企业稳定组织。
func TestOrgVersionLinks(t *testing.T) {
	db := orgDB(t)
	// 新增及预约先在原 Holo 目录预留单位，历史仍引用原编号。
	mustExec(t, db, `UPDATE hcm_org_version SET parent_id=12`)
	expectState(t, db, `UPDATE hcm_org_version SET parent_id=21`, "23503")
	expectState(t, db, `UPDATE hcm_org_version SET merge_id=21`, "23503")
	expectState(t, db, `UPDATE hcm_org_version SET org_id=99`, "23503")
	expectState(t, db, `UPDATE hcm_org_version SET org_id=21`, "23503")
	// 旧单位不能通过物理删除使历史组织悬空。
	expectState(t, db, `DELETE FROM sys_org_units WHERE id=11`, "23503")
	orgInstall(t, db)
	expectState(t, db, `UPDATE hcm_org_version SET org_id=21`, "23503")
}
