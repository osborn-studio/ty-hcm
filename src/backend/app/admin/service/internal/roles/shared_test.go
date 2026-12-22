// 核验开放企业角色入口时的初始账套和有效全树，所有写入均在独立 PostgreSQL 模式内执行。
package roles

import (
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// enterpriseActor 复用真实首管和企业授权，只补有效初始账套及组织映射。
func enterpriseActor(t *testing.T) (*Store, Actor) {
	t.Helper()
	s, a := postgresStore(t)
	a.RequireShared, a.SelectionEnabled, a.Choice = true, true, bookChoice(a.BookID)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), s.client
	// 受控开通的初始账套使用集团根，包含全部下级。
	root := db.OrgUnit.Create().SetTenantID(a.TenantID).SetName("集团").SetCode("ROOT").SetType("COMPANY").SaveX(ctx)
	db.HcmProvision.Create().SetTenantID(int64(a.TenantID)).SetRootOrgID(int64(root.ID)).SetInitialBookID(a.BookID).
		SetAdminUserID(int64(a.UserID)).SetState("ACTIVE").SetKind("GROUP").SetTimeZone("UTC").
		SetCustomerKey("enterprise").SetRequestKey("setup").SetOperator("reviewer").SetEvidence("review").SetDigest("initial").ExecX(ctx)
	db.HcmBookOrg.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetOrgID(int64(root.ID)).SetPurpose("SUMMARY").
		SetBusiness("HR").SetIncludeChildren(true).SetValidFrom(time.Now().Add(-time.Hour)).SetEvidence("approved").ExecX(ctx)
	return s, a
}

// enterpriseCreate 由企业管理员选定稳定编码。
func enterpriseCreate(name, code string) Change {
	c := createInput(name)
	c.Code = code
	return c
}

// TestSharedAdmission 当前选账有效但未覆盖全部账套时不允许进入企业级目录。
func TestSharedAdmission(t *testing.T) {
	s, a := enterpriseActor(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 新增另一项获准管理资格后，仍只能在初始账套办理。
	other := scopetest.Grant(t, s.client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	c := prepared(t, s, a, enterpriseCreate("薪酬专员", "payroll"))
	child := a
	child.BookID, child.Choice = other, bookChoice(other)
	_, _, err := s.List(ctx, child, Filter{})
	expect(t, err, ErrForbidden)
	// 确认前新增无管理资格的启用账套，旧预览不得放行。
	s.client.HcmBook.Create().SetTenantID(int64(a.TenantID)).SetCode("C").SetName("独立账套").SetStatus("ENABLED").SetTimeZone("UTC").ExecX(ctx)
	_, err = s.Change(ctx, a, c)
	expect(t, err, ErrForbidden)
	_, err = s.Preview(ctx, a, c)
	expect(t, err, ErrForbidden)
}

// TestSharedMapping 仅初始账套、有效根和包含下级的当前映射同时存在时可办理。
func TestSharedMapping(t *testing.T) {
	s, a := enterpriseActor(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), s.client
	c := prepared(t, s, a, enterpriseCreate("店长", "store"))
	// 预览后关闭下级范围，锁后重新检查。
	db.HcmBookOrg.Update().SetIncludeChildren(false).ExecX(ctx)
	_, err := s.Change(ctx, a, c)
	expect(t, err, ErrForbidden)
	// 到期后与未批准的映射同样处理。
	db.HcmBookOrg.Update().SetIncludeChildren(true).SetValidUntil(time.Now().Add(-time.Minute)).ExecX(ctx)
	_, _, err = s.List(ctx, a, Filter{})
	expect(t, err, ErrForbidden)
	// 保留旧映射不能绕过失效根检查。
	db.HcmBookOrg.Update().ClearValidUntil().ExecX(ctx)
	db.OrgUnit.Update().SetStatus("OFF").ExecX(ctx)
	_, err = s.Preview(ctx, a, c)
	expect(t, err, ErrForbidden)
}

// TestEnterpriseCode 对预设、已用编码和新建内容一并校验。
func TestEnterpriseCode(t *testing.T) {
	s, a := enterpriseActor(t)
	// 预设、系统命名空间和含空格的编码不得申请。
	for code, want := range map[string]error{"": ErrInvalid, "bad code": ErrInvalid, "PLATFORM:admin": ErrForbidden, "hcm:custom:fake": ErrForbidden} {
		_, err := s.Preview(t.Context(), a, enterpriseCreate("财务", code))
		expect(t, err, want)
	}
	r := submit(t, s, a, enterpriseCreate("店长", "store-manager"))
	_, err := s.Preview(t.Context(), a, enterpriseCreate("出纳", "STORE-MANAGER"))
	expect(t, err, ErrConflict)
	// 改名时不可带入新编码，正常改名保留原编码。
	c := nextAction(r, "EDIT")
	c.Name, c.Code = "门店店长", "new-code"
	_, err = s.Preview(t.Context(), a, c)
	expect(t, err, ErrInvalid)
	c.Code = ""
	if updated := submit(t, s, a, c); updated.Code != "store-manager" || updated.ID != r.ID {
		t.Fatal("角色改名更换了稳定身份")
	}
}

// TestEnterprisePresets 四个预设始终拒绝企业生命周期动作。
func TestEnterprisePresets(t *testing.T) {
	s, a := enterpriseActor(t)
	rows, count, err := s.List(t.Context(), a, Filter{})
	expect(t, err, nil)
	if count != 4 || len(rows) != 4 {
		t.Fatal("企业预设不完整")
	}
	// 每个预设均不可通过编辑、启停、归档及删除变更。
	for _, r := range rows {
		for _, action := range []string{"EDIT", "ENABLE", "DISABLE", "ARCHIVE", "DELETE"} {
			_, err = s.Preview(t.Context(), a, nextAction(r, action))
			expect(t, err, ErrForbidden)
		}
	}
}
