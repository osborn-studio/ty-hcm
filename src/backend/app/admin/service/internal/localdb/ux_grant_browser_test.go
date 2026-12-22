//go:build uxacceptance

// 只在新建的隔离模式中为角色上限和成员授权准备合成核准来源。
package localdb

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/uxisolation"
	"os"
	"path/filepath"
	"testing"
)

// TestOrgUXBrowserGrant 从组织预填到本人回读，角色授权不能重复登记目录。
func TestOrgUXBrowserGrant(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	checkFixture(t, uxisolation.ValidateTarget(raw, "automation"))
	d, err := OpenTest(t.Context(), raw)
	checkFixture(t, err)
	t.Cleanup(d.Close)
	checkFixture(t, d.Prepare(t.Context()))
	secret := rand.Text()
	seedBrowser(t, d, secret)
	storesForBrowser(t)
	h := serveBrowser(d)
	t.Cleanup(h.Close)
	runBrowserSpec(t, h.URL, secret, "organization-ux-member")
	verifyRow(t, d, "select count(*)=1 from sys_membership_roles where membership_id=4 and role_id=5")
	verifyRow(t, d, "select count(*)=1 from hcm_assignment where membership_id=4 and role_id=5 and book_id=1 and revoked_at is null")
	verifyRow(t, d, "select count(*)=1 and min(scope_key)='4' from hcm_member_scope where role_id=5 and book_id=1")
	runBrowserSpec(t, h.URL, secret, "organization-ux-revoke")
	verifyRow(t, d, "select count(*)=1 from hcm_assignment where membership_id=4 and role_id=5 and book_id=1 and revoked_at is not null")
}

// storesForBrowser 仅临时授予合成管理人转授资格。对象键使用稳定组织主键。
func storesForBrowser(t *testing.T) {
	const sample = `[{"tenantId":1,"bookId":"1","version":"ux-store","managers":[{"userId":1,"personKey":"demo-1"}],"items":[
 {"id":"view","name":"排班查看","resource":"schedule","action":"view","objects":[
 {"id":"river","name":"滨江店","kind":"STORE","key":"4","group":""},
 {"id":"west","name":"西湖店","kind":"STORE","key":"5","group":""}
  ]}]},
 {"tenantId":1,"bookId":"2","version":"ux-pine","managers":[{"userId":2,"personKey":"demo-2"}],"items":[
 {"id":"view","name":"排班查看","resource":"schedule","action":"view","objects":[{"id":"river","name":"滨江店","kind":"STORE","key":"4","group":""}]}]}]`
	file := filepath.Join(t.TempDir(), "stores.json")
	checkFixture(t, os.WriteFile(file, []byte(sample), 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
}
