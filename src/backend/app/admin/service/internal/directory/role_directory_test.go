// Holo 企业角色、角色成员及权限树在平台目录中同源回读。
package directory

import (
	"slices"
	"testing"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
)

// directoryRoleSample 使用两个独立企业，合成一个不带成员的自定义角色。
func directoryRoleSample(t *testing.T) (orgSample, *Operation) {
	t.Helper()
	s := newOrgSample(t)
	if err := SeedPermissions(s.ctx, s.db); err != nil {
		t.Fatal(err)
	}
	ids := s.db.Permission.Query().Where(permission.CodeIn("directory:org:read", "directory:org:write")).IDsX(s.ctx)
	slices.Sort(ids)
	// 复用同一权限点，跨企业重名角色不影响当前企业。
	s.db.Role.Create().SetTenantID(2).SetName("客服").SetCode("front").SetStatus("ON").ExecX(s.ctx)
	return s, &Operation{Admin: true, Data: &api.DirectoryItem{Name: "客服", Code: "front", SortOrder: 9, Status: "ON", PermissionIds: ids}}
}

// directorySingleRole 通过租户目录读取唯一一条角色记录。
func directorySingleRole(t *testing.T, s orgSample) *api.DirectoryItem {
	t.Helper()
	got, err := listRoles(s.ctx, s.db, 1, &api.DirectoryQuery{Page: 1, PageSize: 1, Keyword: "客服"})
	if err != nil || got.Total != 1 || len(got.Items) != 1 {
		t.Fatalf("列表错误 %v %v", got, err)
	}
	return got.Items[0]
}

// TestDirectoryRoleLifecycle 创建、编辑及撤销权限，旧码和未提交字段保持不变。
func TestDirectoryRoleLifecycle(t *testing.T) {
	s, op := directoryRoleSample(t)
	id := s.save(t, saveRole, op, nil)
	row := directorySingleRole(t, s)
	if row.Id != id || row.Code != "front" || !slices.Equal(row.PermissionIds, op.Data.PermissionIds) {
		t.Fatal(row)
	}
	// 局部更新只修改说明，不重写原权限。
	change := &Operation{Admin: true, ID: id, Mask: []string{"description"}, Data: &api.DirectoryItem{Description: "总台"}}
	s.save(t, saveRole, change, nil)
	row = directorySingleRole(t, s)
	if row.Description != "总台" || row.SortOrder != 9 || len(row.PermissionIds) != 2 {
		t.Fatal(row)
	}
	assertClearedPermissions(t, s, change)
}

// assertClearedPermissions 显式清空权限后读到空集合。
func assertClearedPermissions(t *testing.T, s orgSample, change *Operation) {
	t.Helper()
	change.Mask = []string{"permissionIds"}
	s.save(t, saveRole, change, nil)
	if len(directorySingleRole(t, s).PermissionIds) != 0 {
		t.Fatal("旧权限仍可用")
	}
}

// TestDirectoryRoleBoundaries 校验同企业重码、伪造编号、禁写预设和超范围转授。
func TestDirectoryRoleBoundaries(t *testing.T) {
	s, op := directoryRoleSample(t)
	op.Admin = false
	s.save(t, saveRole, op, ErrForbidden)
	op.Admin = true
	s.save(t, saveRole, op, nil)
	s.save(t, saveRole, op, ErrConflict)
	// 非目录权限不得授予。
	op.Data.Name, op.Data.Code = "餐厅", "host"
	op.Data.PermissionIds = []uint32{9999}
	s.save(t, saveRole, op, ErrInvalid)
	// 不允许改受保护预设。
	preset := s.db.Role.Create().SetTenantID(1).SetCode("platform:admin").SetName("管理").SetIsProtected(true).SaveX(s.ctx)
	change := &Operation{Admin: true, ID: preset.ID, Mask: []string{"name"}, Data: &api.DirectoryItem{Name: "高管"}}
	s.save(t, saveRole, change, ErrForbidden)
}
