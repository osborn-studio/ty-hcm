// 已核准模板与 Holo 通用角色关系必须并存，不能把业务权限上限直接当作成员授权。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// enterpriseMemberRole 创建空白自定义角色，再使用实际企业模板服务发布业务上限。
func enterpriseMemberRole(t *testing.T, f *fixture) uint32 {
	t.Helper()
	active := bookRoleAction(t, f, object{"action": "CREATE", "name": "排班核对员", "code": "roster-read", "description": "门店排班核对"})
	id := uint32(active["id"].(float64))
	f.approveTemplate(t, templateRequest(f.roleView(t, id), "EDIT", []object{templateRule()}))
	bookRoleAction(t, f, object{"action": "ENABLE", "id": id, "expectedVersion": "2"})
	return id
}

// addEnterpriseMember 仅分配通用角色，不传任何业务范围。
func addEnterpriseMember(t *testing.T, f *fixture, id uint32, status int) object {
	t.Helper()
	submitted := newAccountInput(t, f)
	data := object{"username": submitted["username"], "realname": submitted["realname"], "password": submitted["password"], "roleIds": []any{id}, "status": "NORMAL"}
	return f.call(t, "users", object{"data": data, "requestKey": rand.Text()}, status)
}

// TestEnterpriseMember 角色持有业务模板时新建账号并分配，未办理人员范围前不产生授权。
func TestEnterpriseMember(t *testing.T) {
	f := templateFixture(t)
	id := enterpriseMemberRole(t, f)
	receipt := addEnterpriseMember(t, f, id, 200)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	if db.MembershipRole.Query().Where(membershiprole.RoleID(id)).CountX(ctx) != 1 {
		t.Fatal("通用分工未写入")
	}
	if db.HcmAssignment.Query().Where(hcmassignment.RoleID(int64(id))).ExistX(ctx) || db.HcmMemberScope.Query().Where(hcmmemberscope.RoleID(int64(id))).ExistX(ctx) {
		t.Fatal("目录关系产生了业务授权")
	}
	user := memberEntry(t, f, "users", receipt["id"])
	f.putDirectory(t, fmt.Sprint("users/", user["id"]), dirUpdate(user, "roleIds", []any{}), 200)
	if sizeOf(memberEntry(t, f, "roles", float64(id))["memberIds"]) > 0 {
		t.Fatal("角色成员未撤回")
	}
}

// TestEnterpriseUnknownPermission 普通业务角色混入未知权限时不能走正常模板路径。
func TestEnterpriseUnknownPermission(t *testing.T) {
	f := templateFixture(t)
	id := enterpriseMemberRole(t, f)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	p := db.Permission.Create().SetName("来源缺失").SetCode("hcm:scope:unknown:read").SetStatus("ON").SaveX(ctx)
	db.RolePermission.Create().SetTenantID(1).SetPermissionID(p.ID).SetStatus("ON").SetEffect("ALLOW").SetRoleID(id).ExecX(ctx)
	addEnterpriseMember(t, f, id, 403)
	if db.MembershipRole.Query().Where(membershiprole.RoleID(id)).ExistX(ctx) {
		t.Fatal("未核准的权限被当作模板分配")
	}
}

// TestEnterpriseLostCatalog 失去可转授目录时，不能按历史模板的权限码继续分配。
func TestEnterpriseLostCatalog(t *testing.T) {
	f := templateFixture(t)
	id := enterpriseMemberRole(t, f)
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", "")
	addEnterpriseMember(t, f, id, 403)
}

// TestEnterpriseMixedTree 编辑通用权限保留上限。并存的角色仍能作为通用分工单独分配。
func TestEnterpriseMixedTree(t *testing.T) {
	f := templateFixture(t)
	id := enterpriseMemberRole(t, f)
	role := memberEntry(t, f, "roles", float64(id))
	permissions := f.call(t, "permissions?all=true", nil, 200)["items"].([]any)
	in := dirUpdate(role, "permissionIds", []any{permissions[0].(object)["id"]})
	f.putDirectory(t, fmt.Sprint("roles/", id), in, 200)
	if sizeOf(f.roleView(t, id)["current"]) != 1 {
		t.Fatal("授权树清空了业务模板")
	}
	addEnterpriseMember(t, f, id, 200)
}
