// 用户多选、局部保存、分支筛选及跨企业关联保护。
package directory

import (
	"crypto/rand"
	"slices"
	"testing"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"golang.org/x/crypto/bcrypt"
)

// directoryUserSample 预置同企业两岗两角，另一个企业存在同名组织。
func directoryUserSample(t *testing.T) (orgSample, *Operation) {
	t.Helper()
	s, roleOp := directoryRoleSample(t)
	s.db.Tenant.Create().SetID(1).SetName("门店集团").SetCode("current").SetStatus("ON").ExecX(s.ctx)
	a := s.save(t, saveRole, roleOp, nil)
	roleOp.Data.Code, roleOp.Data.Name = "chief", "主管"
	b := s.save(t, saveRole, roleOp, nil)
	// 两个岗位分属上下级。
	x := s.db.Position.Create().SetTenantID(1).SetOrgUnitID(s.root).SetName("接待").SetCode("front").SetStatus("ON").SaveX(s.ctx)
	y := s.db.Position.Create().SetTenantID(1).SetOrgUnitID(s.child).SetName("组长").SetCode("leader").SetStatus("ON").SaveX(s.ctx)
	hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return s, &Operation{Admin: true, PasswordHash: string(hash), Data: &api.DirectoryItem{Username: rand.Text(), Realname: "林经理",
		Status: "NORMAL", OrgUnitIds: []uint32{s.root, s.child}, PositionIds: []uint32{x.ID, y.ID}, RoleIds: []uint32{a, b}}}
}

// directoryOnlyUser 仅读取本企业、所选部门下的账号。
func directoryOnlyUser(t *testing.T, s orgSample) *api.DirectoryItem {
	t.Helper()
	q := &api.DirectoryQuery{Page: 1, PageSize: 1, OrgUnitId: s.child}
	users, err := listUsers(s.ctx, s.db, 1, q)
	if err != nil || users.Total != 1 || len(users.Items) != 1 {
		t.Fatalf("用户 %v，错误 %v", users, err)
	}
	return users.Items[0]
}

// TestDirectoryUserRelations 多值写入回读及两处关系一致。
func TestDirectoryUserRelations(t *testing.T) {
	s, op := directoryUserSample(t)
	id := s.save(t, saveUser, op, nil)
	// 与登录流程共用有效主凭据，响应不得带出传输或存储凭据。
	if s.db.UserCredential.Query().Where(usercredential.UserID(id)).CountX(s.ctx) != 1 {
		t.Fatal("缺失用户凭据")
	}
	row := directoryOnlyUser(t, s)
	if row.Id != id || row.Realname != "林经理" || row.Password != "" {
		t.Fatal(row)
	}
	// 多选回读与角色成员列表都使用相同的稳定标识。
	if !slices.Equal(row.OrgUnitIds, op.Data.OrgUnitIds) || !slices.Equal(row.PositionIds, op.Data.PositionIds) {
		t.Fatal(row)
	}
	if !slices.Equal(row.RoleIds, op.Data.RoleIds) || !slices.Equal(directorySingleRole(t, s).MemberIds, []uint32{id}) {
		t.Fatal(row)
	}
	assertRetainedLinks(t, s, id)
}

// assertRetainedLinks 仅变更联系电话，关联保持。
func assertRetainedLinks(t *testing.T, s orgSample, id uint32) {
	t.Helper()
	change := &Operation{ID: id, Admin: true, Mask: []string{"phone"}, Data: &api.DirectoryItem{Phone: "12345678"}}
	s.save(t, saveUser, change, nil)
	after := directoryOnlyUser(t, s)
	if after.Phone != "12345678" || len(after.RoleIds) != 2 || len(after.OrgUnitIds) != 2 || len(after.PositionIds) != 2 {
		t.Fatal(after)
	}
}

// TestDirectoryClearRoles 清空角色后原成员不再可见，组织和岗位保持原值。
func TestDirectoryClearRoles(t *testing.T) {
	s, op := directoryUserSample(t)
	id := s.save(t, saveUser, op, nil)
	change := &Operation{ID: id, Admin: true, Mask: []string{"roleIds"}, Data: &api.DirectoryItem{}}
	s.save(t, saveUser, change, nil)
	row := directoryOnlyUser(t, s)
	if len(row.RoleIds) != 0 || len(row.PositionIds) != 2 || len(directorySingleRole(t, s).MemberIds) != 0 {
		t.Fatal(row)
	}
	// 补回角色只能授予已启用的企业角色。
	s.save(t, saveRole, &Operation{ID: op.Data.RoleIds[0], Admin: true, Mask: []string{"status"}, Data: &api.DirectoryItem{Status: "OFF"}}, nil)
	change.Data.RoleIds = op.Data.RoleIds
	s.save(t, saveUser, change, ErrForbidden)
}

// TestDirectoryInvalidRelations 非本企业或岗位不匹配均返回拒绝，事务不留下账号。
func TestDirectoryInvalidRelations(t *testing.T) {
	s, op := directoryUserSample(t)
	op.Data.OrgUnitIds = []uint32{s.root, s.foreign}
	s.save(t, saveUser, op, ErrForbidden)
	op.Data.OrgUnitIds = []uint32{s.root}
	s.save(t, saveUser, op, ErrInvalid)
	// 已尝试新建的账号、凭据均须一起回滚。
	if s.db.User.Query().CountX(s.ctx) != 0 || s.db.UserCredential.Query().CountX(s.ctx) != 0 {
		t.Fatal("事务回滚残留")
	}
	q := &api.DirectoryQuery{OrgUnitId: s.foreign}
	if _, err := listUsers(s.ctx, s.db, 1, q); err != ErrNotFound {
		t.Fatal(err)
	}
}
