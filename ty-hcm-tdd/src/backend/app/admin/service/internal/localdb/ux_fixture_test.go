// 演示样本使用隔离 schema 复验，不连接人工演示库。
package localdb

import (
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/uxisolation"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"testing"
	"time"
)

// TestOrgUXIsolationSample 同名部门属于不同父节点，历史和账号均可追溯。
func TestOrgUXIsolationSample(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未配置隔离测试库")
	}
	// 仅显式选择人员专库时切换测试用途，未知配置不得用于装载样本。
	purpose := "automation"
	switch os.Getenv("PLAT_TEST_PROFILE") {
	case "":
	case "per-126275":
		purpose = "per-126275"
	default:
		t.Fatal("未识别的自动化测试配置")
	}
	checkFixture(t, uxisolation.ValidateTarget(raw, purpose))
	db, err := OpenTest(t.Context(), raw)
	checkFixture(t, err)
	t.Cleanup(db.Close)
	checkFixture(t, db.Prepare(t.Context()))
	seed, err := os.ReadFile("../uxisolation/testdata/demo.sql")
	checkFixture(t, err)
	_, err = db.db.ExecContext(t.Context(), string(seed))
	checkFixture(t, err)
	verifySample(t, db)
	verifyAdminChoices(t, db)
}

// verifySample 核实样本身份、有效期和管理授权。
func verifySample(t *testing.T, db *Database) {
	checks := []string{
		"select count(distinct parent_id)=2 from sys_org_units where name='前厅部'",
		"select count(*)=1 from sys_org_units where name='滨江店' and leader_id is null",
		"select count(*)=1 from sys_org_units where name='西湖店' and leader_id is not null",
		"select count(*)=1 from hcm_org_version where name='研发2部' and valid_until='2026-12-20'",
		"select count(*)=5 and count(distinct username)=5 from sys_users",
		"select count(*)=3 and bool_and(name not like '%联验%') from hcm_book",
		"select count(*)=1 from hcm_assignment where membership_id=2",
		"select count(*)=3 from hcm_assignment where membership_id=1",
		"select count(*)=1 from hcm_direct_grant where user_id=3 and action_code='audit'",
		"select count(*)=1 from sys_roles where code='store_lead' and not is_protected",
	}
	for _, query := range checks {
		verifyRow(t, db, query)
	}
}

// verifyRow 断言每个样本条件真实成立。
func verifyRow(t *testing.T, db *Database, query string) {
	t.Helper()
	var ok bool
	checkFixture(t, db.db.QueryRowContext(t.Context(), query).Scan(&ok))
	if !ok {
		t.Fatal(query)
	}
}

// checkFixture 任何错误都不能当作样本通过。
func checkFixture(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// verifyAdminChoices 使用正式管理资格判定，防止仅有分配行却无法登录选账。
func verifyAdminChoices(t *testing.T, db *Database) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	at := time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC)
	for uid, want := range map[uint32]int{1: 3, 2: 1, 3: 0, 4: 0} {
		subject := adminscope.Subject{TenantID: 1, UserID: uid, MembershipID: uid, RoleID: 1}
		books, err := adminscope.Active(ctx, db.Client, subject, at)
		checkFixture(t, err)
		if len(books) != want {
			t.Fatalf("样本 %d 管理候选数 %d，期望 %d", uid, len(books), want)
		}
	}
}
