// 用真实企业角色和批量模板投影验证通用用户关系边界。
package rolepolicy

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
)

// custom 建立本企业自定义角色，供用户入口和通用权限树共同核验。
func (f *fixture) custom(code string) uint32 {
	f.t.Helper()
	r := f.tx.Role.Create().SetTenantID(f.q.TenantID).SetName(code).SetCode(code).SetType("TENANT").
		SetStatus("ON").SetIsProtected(false).SaveX(f.ctx)
	f.tx.HcmRoleProfile.Create().SetTenantID(int64(f.q.TenantID)).SetID(int64(r.ID)).
		SetKind("CUSTOM").SetNameKey(code).SetState("ENABLED").ExecX(f.ctx)
	return r.ID
}

// verify 只提供目录入口能够确认的账号和企业。
func (f *fixture) verify(rows []*ent.RolePermission, want error) {
	f.t.Helper()
	q := Query{UserID: f.q.UserID, TenantID: f.q.TenantID, At: f.q.At}
	if err := VerifyProjections(f.ctx, f.tx.Client(), q, rows); !errors.Is(err, want) {
		f.t.Fatalf("核验结果 %v，预期 %v", err, want)
	}
}

// links 仅查目标角色的权限关系。
func (f *fixture) links() []*ent.RolePermission {
	return f.tx.RolePermission.Query().Where(rolepermission.RoleID(f.q.RoleID)).AllX(f.ctx)
}

// TestProjectionsApproved 核准的业务上限可被通用用户入口识别，不会附加个人权限。
func TestProjectionsApproved(t *testing.T) {
	f := setup(t, "platform:admin")
	admin := f.links()
	f.verify(admin, roles.ErrForbidden)
	f.q.RoleID = f.custom("store")
	f.apply(f.rules)
	rows := f.links()
	if len(rows) != 2 {
		t.Fatal("缺少模板投影")
	}
	f.verify(rows, nil)
	f.verify(append(rows, admin...), roles.ErrForbidden)
	// 仅读取既有投影，不能增加除首管外的任何分配。
	if f.tx.HcmAssignment.Query().CountX(f.ctx) != 1 || f.tx.HcmMemberScope.Query().CountX(f.ctx) != 1 ||
		f.tx.HcmGrant.Query().CountX(f.ctx) != 3 {
		t.Fatal("检查投影时写入了授权")
	}
	f.q.At = f.rules[0].Until
	f.verify(rows, roles.ErrForbidden)
}

// TestProjectionsNoBorrow 相同权限不能由一个角色的范围为另一角色作证。
func TestProjectionsNoBorrow(t *testing.T) {
	f := setup(t, "hcm:hr")
	f.q.RoleID = f.custom("front")
	f.apply(f.rules)
	a := f.links()
	f.q.RoleID = f.custom("back")
	f.tx.RolePermission.Create().SetTenantID(f.q.TenantID).SetRoleID(f.q.RoleID).
		SetPermissionID(*a[0].PermissionID).SetStatus("ON").SetEffect("ALLOW").ExecX(f.ctx)
	f.verify(append(a, f.links()...), roles.ErrForbidden)
	// 同一角色里的未知关联和拒绝仍须拒绝。
	f.verify(append(a, a[0]), roles.ErrForbidden)
	f.verify(append(a, nil), roles.ErrForbidden)
	f.tx.RolePermission.UpdateOneID(a[0].ID).SetEffect("DENY").ExecX(f.ctx)
	f.verify(a, roles.ErrForbidden)
}

// TestProjectionsAllBooks 一条企业级投影覆盖多账套时必须逐本核准。
func TestProjectionsAllBooks(t *testing.T) {
	f := setup(t, "hcm:management")
	f.q.RoleID = f.custom("regional")
	other := f.splitBooks()
	rows := f.links()
	f.verify(rows, nil)
	f.publish(f.cat)
	f.verify(rows, roles.ErrForbidden)
	// 变更任一账套的审批版本或操作者均需停止办理。
	other.Version = "new"
	f.publish(f.cat, other)
	f.verify(rows, roles.ErrForbidden)
	other.Version = "v2"
	other.Managers[0].UserID++
	f.publish(f.cat, other)
	f.verify(rows, roles.ErrForbidden)
}

// TestProjectionsUntrusted 目录、字段和规则标识三者均不能只凭权限编号放行。
func TestProjectionsUntrusted(t *testing.T) {
	f := setup(t, "hcm:employee")
	f.q.RoleID = f.custom("shop")
	f.apply(f.rules)
	rows, g := f.links(), f.grant()
	f.tx.HcmGrant.UpdateOneID(g.ID).SetRuleKey("scope:forged").ExecX(f.ctx)
	f.verify(rows, roles.ErrForbidden)
	f.tx.HcmGrant.UpdateOneID(g.ID).SetRuleKey(g.RuleKey).SetFieldPolicy([]byte(`{"masked":true}`)).ExecX(f.ctx)
	f.verify(rows, roles.ErrForbidden)
	// 目录停用后不得从用户管理顺手修复。
	f.tx.HcmGrant.UpdateOneID(g.ID).SetFieldPolicy(g.FieldPolicy).ExecX(f.ctx)
	f.tx.Menu.UpdateOneID(uint32(g.MenuID)).SetStatus(menu.StatusOff).ExecX(f.ctx)
	f.verify(rows, roles.ErrForbidden)
}

// TestProjectionsMissingScope 空输入无业务授权，空依赖不能通过。
func TestProjectionsMissingScope(t *testing.T) {
	if !errors.Is(VerifyProjections(t.Context(), nil, Query{}, nil), roles.ErrInvalid) {
		t.Fatal("缺少事务客户端未拒绝")
	}
}
