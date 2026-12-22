// 平台角色、企业扩展和成员关联的联合有效性验收。
package accountdirectory

import (
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// addRole 创建一个平台角色及对应企业扩展。
func (f *fixture) addRole(t *testing.T, name, platformState, profileState string) *ent.Role {
	t.Helper()
	r := f.db.Role.Create().SetTenantID(f.tenant.ID).SetCode("role-" + name).SetName(name).
		SetType(role.TypeTenant).SetStatus(role.Status(platformState)).SaveX(f.ctx)
	f.db.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(f.tenant.ID)).SetNameKey(name).
		SetKind("CUSTOM").SetState(profileState).SaveX(f.ctx)
	return r
}

// roleLinkInput 聚合成员角色关联夹具参数。
type roleLinkInput struct {
	account account    // 目标账号
	role    *ent.Role  // 目标角色
	state   string     // 关联状态
	start   *time.Time // 生效时刻
	end     *time.Time // 结束时刻
}

// linkRole 建立带有效区间的成员角色关联。
func (f *fixture) linkRole(t *testing.T, in roleLinkInput) {
	t.Helper()
	f.db.MembershipRole.Create().SetTenantID(f.tenant.ID).SetMembershipID(in.account.member.ID).SetRoleID(in.role.ID).
		SetStatus(membershiprole.Status(in.state)).SetNillableStartAt(in.start).SetNillableEndAt(in.end).SaveX(f.ctx)
}

// TestRoleFilterAndNames 角色筛选和名称展示使用同一套有效条件。
func TestRoleFilterAndNames(t *testing.T) {
	f := newFixture(t)
	first := f.addAccount(t, accountSpec{username: "role-a", epoch: true})
	second := f.addAccount(t, accountSpec{username: "role-b", epoch: true})
	alpha := f.addRole(t, "Alpha", "ON", "ENABLED")
	beta := f.addRole(t, "Beta", "ON", "ENABLED")
	f.linkRole(t, roleLinkInput{account: first, role: alpha, state: "ACTIVE"})
	f.linkRole(t, roleLinkInput{account: first, role: beta, state: "ACTIVE"})
	f.linkRole(t, roleLinkInput{account: second, role: alpha, state: "ACTIVE"})
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{RoleID: alpha.ID})
	expectError(t, err, nil)
	if total != 2 || len(rows) != 2 || rows[0].ID != first.user.ID || rows[1].ID != second.user.ID {
		t.Fatalf("角色过滤错误：%+v，total=%d", rows, total)
	}
	row, err := One(f.ctx, f.db, f.scope(), first.user.ID)
	expectError(t, err, nil)
	if !slices.Equal(row.Roles, []string{"Alpha", "Beta"}) {
		t.Fatalf("当前角色名称错误：%+v", row.Roles)
	}
}

// TestInvalidRoleRelations 任一角色关系失效都不得用于筛选或展示。
func TestInvalidRoleRelations(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "invalid-roles", epoch: true})
	future := f.at.Add(time.Hour)
	futureRole := f.addRole(t, "Future", "ON", "ENABLED")
	offRole := f.addRole(t, "Off", "OFF", "ENABLED")
	disabledRole := f.addRole(t, "Disabled", "ON", "DISABLED")
	archivedRole := f.addRole(t, "Archived", "ON", "ENABLED")
	f.db.HcmRoleProfile.UpdateOneID(int64(archivedRole.ID)).SetArchivedAt(f.at.Add(-time.Minute)).ExecX(f.ctx)
	f.linkRole(t, roleLinkInput{account: a, role: futureRole, state: "ACTIVE", start: &future})
	f.linkRole(t, roleLinkInput{account: a, role: offRole, state: "ACTIVE"})
	f.linkRole(t, roleLinkInput{account: a, role: disabledRole, state: "ACTIVE"})
	f.linkRole(t, roleLinkInput{account: a, role: archivedRole, state: "ACTIVE"})
	assertNoCurrentRole(t, f, a)
	assertRoleAbsent(t, f, futureRole.ID)
	assertRoleAbsent(t, f, offRole.ID)
	assertRoleAbsent(t, f, disabledRole.ID)
	assertRoleAbsent(t, f, archivedRole.ID)
}

// assertRoleAbsent 核对无效角色不能筛出账号。
func assertRoleAbsent(t *testing.T, f *fixture, roleID uint32) {
	t.Helper()
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{RoleID: roleID})
	expectError(t, err, nil)
	if total != 0 || len(rows) != 0 {
		t.Fatalf("无效角色仍命中：%+v，total=%d", rows, total)
	}
}

// assertNoCurrentRole 失效关联不能在详情中继续显示。
func assertNoCurrentRole(t *testing.T, f *fixture, a account) {
	row, err := One(f.ctx, f.db, f.scope(), a.user.ID)
	expectError(t, err, nil)
	if len(row.Roles) != 0 {
		t.Fatalf("失效角色仍展示：%+v", row.Roles)
	}
}
