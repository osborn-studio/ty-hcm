// 选账模式的 Holo 通用角色写入只承接权限树，身份和生命周期从企业入口办理。
package directory

import (
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"slices"
	"testing"
)

// TestDirectoryBookRoleGuard 开启选账后，不能从通用写入口创建角色或绕过生命周期确认。
func TestDirectoryBookRoleGuard(t *testing.T) {
	s, op := directoryRoleSample(t)
	id := s.save(t, saveRole, op, nil)
	op.BookID = 1
	op.Data.Name, op.Data.Code = "新角色", "newrole"
	s.save(t, saveRole, op, ErrForbidden)
	// 各类身份字段均不接受，权限和身份混合提交也拒绝。
	op.ID = id
	for _, mask := range [][]string{{"name"}, {"code"}, {"status"}, {"description"}, {"sortOrder"}, {"permissionIds", "code"}} {
		op.Mask = mask
		s.save(t, saveRole, op, ErrForbidden)
	}
	if row := directorySingleRole(t, s); row.Code != "front" || row.Status != "ON" || len(row.PermissionIds) != 2 {
		t.Fatal("原角色被绕过企业入口修改")
	}
}

// TestDirectoryBookRolePermission 旧编码和系统自动分配的自定义编码都允许维护通用权限树，不能把草稿变成已启用。
func TestDirectoryBookRolePermission(t *testing.T) {
	s, op := directoryRoleSample(t)
	id := s.save(t, saveRole, op, nil)
	change := &Operation{Admin: true, BookID: 1, ID: id, Mask: []string{"permissionIds"}, Data: &api.DirectoryItem{}}
	s.save(t, saveRole, change, nil)
	// 模拟早期平台生成的草稿，业务身份只能经生命周期入口推进。
	s.db.Role.UpdateOneID(id).SetCode("hcm:custom:legacy").SetStatus("OFF").ExecX(s.ctx)
	s.db.HcmRoleProfile.UpdateOneID(int64(id)).SetState("DRAFT").ExecX(s.ctx)
	change.Data.PermissionIds = op.Data.PermissionIds
	s.save(t, saveRole, change, nil)
	row := directorySingleRole(t, s)
	if row.Code != "hcm:custom:legacy" || row.Status != "OFF" || !slices.Equal(row.PermissionIds, op.Data.PermissionIds) ||
		s.db.HcmRoleProfile.GetX(s.ctx, int64(id)).State != "DRAFT" {
		t.Fatal("目录权限写入覆盖了角色状态或编码")
	}
	// 归档后不可继续维护通用权限。
	s.db.HcmRoleProfile.UpdateOneID(int64(id)).SetState("ARCHIVED").ExecX(s.ctx)
	s.save(t, saveRole, change, ErrForbidden)
}
