//go:build uxacceptance

// 同一门店两段历史在一次性测试模式内复原，不能改变人工演示组织。
package localdb

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/uxisolation"
	"os"
	"testing"
)

// TestOrgUXBrowserHistory 验证原编号、变更日期与表单只读保护。
func TestOrgUXBrowserHistory(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	checkFixture(t, uxisolation.ValidateTarget(raw, "automation"))
	d, err := OpenTest(t.Context(), raw)
	checkFixture(t, err)
	t.Cleanup(d.Close)
	checkFixture(t, d.Prepare(t.Context()))
	secret := rand.Text()
	seedBrowser(t, d, secret)
	addStoreHistory(t, d)
	h := serveBrowser(d)
	t.Cleanup(h.Close)
	runBrowserSpec(t, h.URL, secret, "organization-ux-history")
	verifyRow(t, d, "select count(*)=2 from hcm_org_version where org_id=4")
}

// addStoreHistory 对门店和下属部门同时构建跨品牌的前后段。
func addStoreHistory(t *testing.T, d *Database) {
	const sql = `
 UPDATE hcm_org_version SET valid_until=DATE '2026-12-20' WHERE org_id IN (4,6);
 INSERT INTO hcm_org_version(tenant_id,org_id,parent_id,leader_id,kind,brand,name,code,status,valid_from,effective_at,approval_id,actor_id,evidence,applied_at)
 SELECT tenant_id,org_id,CASE WHEN org_id=4 THEN 3 ELSE parent_id END,leader_id,kind,'creek',name,code,status,
 '2026-12-20','2026-12-20 00:00+08','history-store-'||org_id,actor_id,'合成历史样本',now()
 FROM hcm_org_version WHERE org_id IN(4,6);
 UPDATE sys_org_units SET parent_id=3,path='/3/4/' WHERE id=4;
 UPDATE sys_org_units SET path='/3/4/6/' WHERE id=6;`
	_, err := d.db.ExecContext(t.Context(), sql)
	checkFixture(t, err)
}
