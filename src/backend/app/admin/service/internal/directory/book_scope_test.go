// 同名候选不泄露另一个企业或未获管理权的组织。
package directory

import (
	"go-wind-admin/app/admin/service/internal/identity"
	"testing"
	"time"
)

// TestOrgUXBookScopeOptions 只按本人候选和已核准映射提供可见范围。
func TestOrgUXBookScopeOptions(t *testing.T) {
	s := newOrgSample(t)
	seedUXBooks(t, s)
	actor := identity.Actor{TenantID: 1, SelectionEnabled: true, Books: []identity.BookOption{
		{ID: 1, Name: "业务账套", Admin: true}, {ID: 2, Name: "业务账套", Admin: true}}}
	store := New(s.db, nil, true)
	rows, err := store.BookOptions(s.ctx, actor)
	if err != nil || len(rows) != 2 {
		t.Fatalf("无法读取两个候选 %v", err)
	}
	if rows[0].ScopeState != "READY" || rows[0].GetOrganizationNames()[0] != "总公司" || !rows[0].EnterpriseManagement {
		t.Fatalf("企业候选错误 %v", rows[0])
	}
	if rows[1].ScopeState != "READY" || rows[1].GetOrganizationNames()[0] != "运营部" || rows[1].EnterpriseManagement {
		t.Fatalf("分支与企业管理混淆 %v", rows[1])
	}
}

// seedUXBooks 同一企业的汇总账与分支使用相同业务名称。
func seedUXBooks(t *testing.T, s orgSample) {
	t.Helper()
	if err := SeedPermissions(s.ctx, s.db); err != nil {
		t.Fatal(err)
	}
	s.db.HcmProvision.Create().SetTenantID(1).SetInitialBookID(1).SetRootOrgID(int64(s.root)).SetAdminUserID(1).
		SetState("ACTIVE").SetKind("GROUP").SetTimeZone("Asia/Shanghai").SetCustomerKey("fixture").SetRequestKey("fixture").
		SetOperator("operator").SetEvidence("核准").SetDigest("test").SaveX(s.ctx)
	for j, org := range []uint32{s.root, s.child} {
		b := s.db.HcmBook.Create().SetTenantID(1).SetCode([]string{"summary", "primary"}[j]).SetStatus("ENABLED").
			SetName("业务账套").SetTimeZone("Asia/Shanghai").SaveX(s.ctx)
		s.db.HcmBookOrg.Create().SetBookID(b.ID).SetTenantID(1).SetBusiness("HR").SetPurpose([]string{"SUMMARY", "PRIMARY"}[j]).
			SetOrgID(int64(org)).SetIncludeChildren(true).SetEvidence("核准").SetValidFrom(time.Now().Add(-time.Hour)).SaveX(s.ctx)
	}
}

// TestOrgUXBookScopeRestricted 业务资格不能换取管理目录，隐藏候选不参与结果。
func TestOrgUXBookScopeRestricted(t *testing.T) {
	s := newOrgSample(t)
	seedUXBooks(t, s)
	store := New(s.db, nil, true)
	a := identity.Actor{TenantID: 1, SelectionEnabled: true}
	if rows, err := store.BookOptions(s.ctx, a); err != nil || len(rows) != 0 {
		t.Fatal("无候选泄露信息")
	}
	a.Books = []identity.BookOption{{ID: 1, Name: "业务账套"}}
	rows, err := store.BookOptions(s.ctx, a)
	if err != nil || len(rows) != 1 || rows[0].EnterpriseManagement || len(rows[0].OrganizationNames) > 0 || rows[0].ScopeState != "RESTRICTED" {
		t.Fatalf("业务候选泄露目录 %v %v", rows, err)
	}
	a.Books[0].Admin = true
	rows, err = store.BookOptions(s.ctx, a)
	if err != nil || len(rows) != 1 || rows[0].EnterpriseManagement {
		t.Fatal("未管理所有账套却放开企业入口")
	}
}

// TestOrgUXBookScopeMissing 不用当前登录名和内部编号补缺失的业务范围。
func TestOrgUXBookScopeMissing(t *testing.T) {
	s := newOrgSample(t)
	seedUXBooks(t, s)
	a := identity.Actor{TenantID: 1, SelectionEnabled: true, Books: []identity.BookOption{{ID: 2, Name: "账套", Admin: true}}}
	s.db.HcmBookOrg.Update().SetOrgID(int64(s.foreign)).ExecX(s.ctx)
	rows, err := New(s.db, nil, true).BookOptions(s.ctx, a)
	if err != nil || len(rows) != 1 || rows[0].ScopeState != "UNAVAILABLE" || rows[0].EnterpriseManagement || len(rows[0].OrganizationNames) != 0 {
		t.Fatalf("跨企业组织不应可见 %v %v", rows, err)
	}
}
