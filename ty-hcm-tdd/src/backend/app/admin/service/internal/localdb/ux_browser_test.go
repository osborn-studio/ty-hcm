//go:build uxacceptance

// 显式运行的浏览器联验。随机数据库模式、临时服务、口令和测试政策均仅在一次用例内有效。
package localdb

import (
	"crypto/rand"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/app/admin/service/internal/uxisolation"
	"golang.org/x/crypto/bcrypt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestOrgUXBrowserSave 登录、选账、预览、保存与重登从实际浏览器发起。
func TestOrgUXBrowserSave(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	checkFixture(t, uxisolation.ValidateTarget(raw, "automation"))
	d, err := OpenTest(t.Context(), raw)
	checkFixture(t, err)
	t.Cleanup(d.Close)
	checkFixture(t, d.Prepare(t.Context()))
	secret := rand.Text()
	seedBrowser(t, d, secret)
	policyForBrowser(t)
	h := serveBrowser(d)
	t.Cleanup(h.Close)
	runBrowserSpec(t, h.URL, secret, "organization-ux-write")
	runBrowserSpec(t, h.URL, secret, "organization-ux-position")
	verifyRow(t, d, "select count(*)=1 from sys_org_units where id=6 and leader_id=4 and name='前厅部'")
	verifyRow(t, d, "select count(*)=2 from hcm_org_version where org_id=6")
	verifyRow(t, d, "select count(*)=1 from hcm_event where event_code='ORG_POLICY_APPLIED'")
	verifyRow(t, d, "select count(*)=0 from sys_membership_roles where membership_id=4")
}

// seedBrowser 每次使用随机测试凭据，源样本自带非空和目标保护。
func seedBrowser(t *testing.T, d *Database, secret string) {
	seed, err := os.ReadFile("../uxisolation/testdata/demo.sql")
	checkFixture(t, err)
	_, err = d.db.ExecContext(t.Context(), string(seed))
	checkFixture(t, err)
	hash, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.DefaultCost)
	checkFixture(t, err)
	_, err = d.db.ExecContext(t.Context(), `INSERT INTO sys_user_credentials(tenant_id,user_id,identity_type,identifier,credential_type,credential,is_primary,status)
 SELECT tenant_id,id,'USERNAME',username,'PASSWORD_HASH',$1,true,'ENABLED' FROM sys_users`, string(hash))
	checkFixture(t, err)
}

// policyForBrowser 没有持久化的企业默认政策，临时授权仅覆盖测试目标。
func policyForBrowser(t *testing.T) {
	type obj = map[string]any
	now := time.Now()
	p := obj{"tenantId": 1, "bookId": "1", "rootId": 6, "action": "UPDATE", "fields": []string{"leaderId"},
		"approver": "ux-review", "evidence": "浏览器隔离样本", "version": "UX-TEST", "from": now.Add(-time.Hour), "until": now.Add(time.Hour)}
	facts := obj{"rules": []obj{}, "assignments": []obj{}, "references": []obj{}, "postings": []obj{}, "costs": []obj{}}
	src := obj{"tenantId": 1, "bookId": "1", "rootId": 1, "evidence": "独立测试", "reviewer": "first-review", "facts": facts, "policies": []obj{p}}
	raw, err := json.Marshal([]obj{src})
	checkFixture(t, err)
	file := filepath.Join(t.TempDir(), "policy.json")
	checkFixture(t, os.WriteFile(file, raw, 0600))
	t.Setenv("PLAT_ORG_APPROVAL_FILE", file)
}

// serveBrowser 只监听环回地址的随机空闲端口。
func serveBrowser(d *Database) *httptest.Server {
	db := d.Client
	auth := identity.New(db, os.Getenv("VITE_AES_KEY"))
	rs := roles.New(db)
	m := service.Management{Directory: directory.NewWithMode(db, auth, directory.BooksMode), Allocations: allocation.New(db, rs), Authority: adminchange.New(rs)}
	return httptest.NewServer(server.NewHTTP(service.NewPlatform(auth, rs, accounts.New(rs, auth), m)))
}

// runBrowserSpec 拒绝向浏览器传递数据库和受控政策配置。
func runBrowserSpec(t *testing.T, url, secret, spec string) {
	cmd := exec.CommandContext(t.Context(), "node", "node_modules/@playwright/test/cli.js", "test", "e2e/"+spec+".spec.ts", "--workers=1", "--reporter=list", "--output", t.TempDir())
	cmd.Dir = "../../../../../../frontend/admin/vue-vben"
	for _, v := range os.Environ() {
		key := strings.ToUpper(strings.SplitN(v, "=", 2)[0])
		if strings.HasPrefix(key, "PLAT_") || strings.HasPrefix(key, "PG") || strings.HasPrefix(key, "UX_") {
			continue
		}
		cmd.Env = append(cmd.Env, v)
	}
	cmd.Env = append(cmd.Env, "UX_WRITE_API="+url, "UX_SAMPLE_PASSWORD="+secret)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	checkFixture(t, cmd.Run())
}
