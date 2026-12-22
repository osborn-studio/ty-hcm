// 通用目录的权限与成员测试，使用独立数据库和合成身份。
package directory

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 目录回归使用真实平台模型。
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// dirEntFixture 为每个用例提供独立的单连接事务数据库。
func dirEntFixture(t *testing.T) (context.Context, *ent.Client) {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	// 不允许内存库打开失败后继续。
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() {
		// 主动关闭客户端，避免测试之间共享连接。
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	return viewer.NewSystemViewerContext(t.Context()), client
}

// TestDirectoryPermissionCatalog 校验初始化幂等及目录树的父子编号。
func TestDirectoryPermissionCatalog(t *testing.T) {
	ctx, db := dirEntFixture(t)
	// 与业务目录共表，不得把平台管理权限作为可授动作。
	db.Permission.Create().SetCode("hcm:platform:manage").SetName("平台管理").ExecX(ctx)
	if err := SeedPermissions(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := SeedPermissions(ctx, db); err != nil {
		t.Fatal(err)
	}
	list, err := listPermissions(ctx, db, 1, &api.DirectoryQuery{All: true})
	// 八个目录权限加一个原有平台权限。
	if err != nil || len(list.Items) != 8 || db.Permission.Query().CountX(ctx) != 9 {
		t.Fatalf("目录 %#v，错误 %v", list, err)
	}
	assertDirectoryTree(t, list.Items)
}

// assertDirectoryTree 验证菜单和维护动作的对应关系。
func assertDirectoryTree(t *testing.T, items []*api.DirectoryItem) {
	t.Helper()
	ids := map[string]uint32{}
	for _, item := range items {
		ids[item.Code] = item.Id
	}
	// 每个维护动作均需挂在相应查看菜单上。
	for _, item := range items {
		if item.Type == "ACTION" && (item.ParentId == 0 || item.ParentId != ids[strings.TrimSuffix(item.Code, "write")+"read"]) {
			t.Fatal(item)
		}
	}
	if ids["directory:role:read"] == 0 || ids["directory:org:write"] == 0 {
		t.Fatal(ids)
	}
}

// TestDirectoryPermissionDecision 校验同名角色隔离、实时撤权与显式拒绝优先。
func TestDirectoryPermissionDecision(t *testing.T) {
	ctx, db := dirEntFixture(t)
	if err := SeedPermissions(ctx, db); err != nil {
		t.Fatal(err)
	}
	directoryActiveActor(ctx, db)
	// 用相同编码在另一个企业建立拒绝项，不应波及本企业。
	pid := db.Permission.Query().Where(permission.Code("directory:org:read")).OnlyIDX(ctx)
	foreignGrant(ctx, db, pid)
	// 本企业中先授权再撤销，最后加入同企业拒绝项。
	r := db.Role.Create().SetTenantID(1).SetCode("clerk").SetName("接待").SetStatus("ON").SaveX(ctx)
	joinPermissionRole(ctx, db, r.ID)
	link := db.RolePermission.Create().SetTenantID(1).SetRoleID(r.ID).SetPermissionID(pid).SetEffect("ALLOW").SetStatus("ON").SaveX(ctx)
	checkCodes(t, db, true)
	link.Update().SetStatus("OFF").ExecX(ctx)
	checkCodes(t, db, false)
	link.Update().SetStatus("ON").ExecX(ctx)
	addDeny(ctx, db, pid)
	checkCodes(t, db, false)
}

// addDeny 通过另一角色拒绝测试同一权限的拒绝优先顺序。
func addDeny(ctx context.Context, db *ent.Client, pid uint32) {
	restrict := db.Role.Create().SetTenantID(1).SetCode("restrict").SetName("限权").SetStatus("ON").SaveX(ctx)
	joinPermissionRole(ctx, db, restrict.ID)
	db.RolePermission.Create().SetTenantID(1).SetRoleID(restrict.ID).SetPermissionID(pid).SetEffect("DENY").SetStatus("ON").ExecX(ctx)
}

// checkCodes 以已经由登录流程核验的角色上下文回查动作。
func checkCodes(t *testing.T, db *ent.Client, want bool) {
	t.Helper()
	a := identity.Actor{TenantID: 1, UserID: 11, MembershipID: 22, Roles: []string{"clerk", "restrict"}}
	got, err := Codes(viewer.NewSystemViewerContext(t.Context()), db, a)
	if err != nil || slices.Contains(got, "directory:org:read") != want {
		t.Fatalf("授权结果 %v 预期 %v，%v", got, want, err)
	}
}

// directoryActiveActor 配置在系统身份核验后仍需复查的账号和成员。
func directoryActiveActor(ctx context.Context, db *ent.Client) {
	db.User.Create().SetTenantID(1).SetID(11).SetUsername("operator").SetRealname("工作人员").SetStatus("NORMAL").ExecX(ctx)
	db.Membership.Create().SetID(22).SetTenantID(1).SetUserID(11).SetStatus("ACTIVE").ExecX(ctx)
}

// foreignGrant 用同名角色的异租户拒绝项验证隔离。
func foreignGrant(ctx context.Context, db *ent.Client, pid uint32) {
	db.Role.Create().SetTenantID(2).SetCode("clerk").SetName("接待").SetStatus("ON").SetID(91).ExecX(ctx)
	db.RolePermission.Create().SetTenantID(2).SetRoleID(91).SetPermissionID(pid).SetEffect("DENY").SetStatus("ON").ExecX(ctx)
}

// TestDirectoryAdminCodes 校验已认证管理员仅在同企业成员有效时得到权限。
func TestDirectoryAdminCodes(t *testing.T) {
	ctx, db := dirEntFixture(t)
	if err := SeedPermissions(ctx, db); err != nil {
		t.Fatal(err)
	}
	directoryActiveActor(ctx, db)
	a := identity.Actor{TenantID: 1, UserID: 11, MembershipID: 22, Admin: true}
	codes, err := Codes(ctx, db, a)
	if err != nil || len(codes) != 8 {
		t.Fatalf("权限 %v，错误 %v", codes, err)
	}
	// 撤去成员后，登录上下文不能继续打开目录。
	db.Membership.UpdateOneID(22).SetStatus("DISABLED").ExecX(ctx)
	if codes, err = Codes(ctx, db, a); err != ErrForbidden || len(codes) != 0 {
		t.Fatalf("无效成员 %v，%v", codes, err)
	}
}

// joinPermissionRole 复制认证完成时刻的有效成员授权前提。
func joinPermissionRole(ctx context.Context, db *ent.Client, roleID uint32) *ent.MembershipRole {
	return db.MembershipRole.Create().SetTenantID(1).SetMembershipID(22).SetRoleID(roleID).SaveX(ctx)
}

// TestDirectoryMembershipRevoked 登录后角色关联被移除，即使上下文中仍有原角色码也应失权。
func TestDirectoryMembershipRevoked(t *testing.T) {
	ctx, db := dirEntFixture(t)
	if err := SeedPermissions(ctx, db); err != nil {
		t.Fatal(err)
	}
	directoryActiveActor(ctx, db)
	pid := db.Permission.Query().Where(permission.Code("directory:org:read")).OnlyIDX(ctx)
	r := db.Role.Create().SetTenantID(1).SetCode("clerk").SetName("接待").SetStatus("ON").SaveX(ctx)
	link := joinPermissionRole(ctx, db, r.ID)
	db.RolePermission.Create().SetTenantID(1).SetRoleID(r.ID).SetPermissionID(pid).SetEffect("ALLOW").SetStatus("ON").ExecX(ctx)
	checkCodes(t, db, true)
	// 撤销单条当前成员关系，不停用全企业共用的角色。
	link.Update().SetStatus("DISABLED").ExecX(ctx)
	checkCodes(t, db, false)
}

// TestDirectoryWriteRequiresRead 无父菜单、仅含维护权限不能展示菜单或操作按钮。
func TestDirectoryWriteRequiresRead(t *testing.T) {
	ctx, db := dirEntFixture(t)
	if err := SeedPermissions(ctx, db); err != nil {
		t.Fatal(err)
	}
	directoryActiveActor(ctx, db)
	pid := db.Permission.Query().Where(permission.Code("directory:org:write")).OnlyIDX(ctx)
	r := db.Role.Create().SetTenantID(1).SetCode("only").SetName("仅维护").SetStatus("ON").SaveX(ctx)
	joinPermissionRole(ctx, db, r.ID)
	db.RolePermission.Create().SetTenantID(1).SetRoleID(r.ID).SetPermissionID(pid).SetStatus("ON").SetEffect("ALLOW").ExecX(ctx)
	a := identity.Actor{TenantID: 1, UserID: 11, MembershipID: 22, Roles: []string{"only"}}
	codes, err := Codes(ctx, db, a)
	// 无有效菜单就不暴露子动作，用户端和服务端结果一致。
	if err != nil || len(codes) != 0 || Allowed(codes, "org", true) {
		t.Fatalf("权限 %v，错误 %v", codes, err)
	}
}

// TestDirectoryNoCrossGrant 不能从另一个角色补出原角色缺失的菜单。
func TestDirectoryNoCrossGrant(t *testing.T) {
	items := []*api.DirectoryItem{{Id: 21, Code: "directory:user:read"}, {Id: 22, ParentId: 21, Code: "directory:user:write"}}
	got := grantCodes(items, map[uint32][]uint32{21: {1}, 22: {2}}, nil)
	if !slices.Equal(got, []string{"directory:user:read"}) {
		t.Fatal(got)
	}
	// 同角色同时获得菜单和动作才可以维护。
	got = grantCodes(items, map[uint32][]uint32{21: {1, 2}, 22: {2}}, nil)
	if !Allowed(got, "user", true) {
		t.Fatal(got)
	}
	got = grantCodes(items, map[uint32][]uint32{21: {1, 2}, 22: {2}}, map[uint32]bool{21: true})
	if len(got) != 0 {
		t.Fatal(got)
	}
}
