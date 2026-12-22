// 显式重新分配需要复用现有通用关系，与不恢复旧授权的角色复启区分。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"
)

// bookMemberSample 只停用一个通用成员关系，保留另一个原有角色用于对照。
func bookMemberSample(t *testing.T) (orgSample, *Operation, uint32) {
	t.Helper()
	s, input := directoryUserSample(t)
	if err := roles.New(s.db).EnsurePresets(s.ctx, 1); err != nil {
		t.Fatal(err)
	}
	uid := s.save(t, saveUser, input, nil)
	row := s.db.MembershipRole.Query().Where(membershiprole.RoleID(input.Data.RoleIds[0])).OnlyX(s.ctx)
	s.db.MembershipRole.UpdateOneID(row.ID).SetStatus(membershiprole.StatusDisabled).ExecX(s.ctx)
	if len(directoryOnlyUser(t, s).RoleIds) != 1 || len(directorySingleRole(t, s).MemberIds) != 0 {
		t.Fatal("停用后的历史投影仍然可用")
	}
	edit := memberRequest(uid, input.Data.RoleIds)
	edit.BookID = 1
	return s, edit, row.ID
}

// TestDirectoryBookRoleReassign 复启后只有管理员显式重新分配才恢复，原唯一关联保持不变。
func TestDirectoryBookRoleReassign(t *testing.T) {
	s, edit, id := bookMemberSample(t)
	s.save(t, saveUser, edit, nil)
	row := s.db.MembershipRole.GetX(s.ctx, id)
	if row.Status != membershiprole.StatusActive || row.AssignedBy == nil || *row.AssignedBy != edit.ActorID || row.AssignedAt == nil {
		t.Fatal("显式重新分配没有更新原始关系")
	}
	// 从用户和角色两个入口分别核对，仅原来的两条关系存在。
	if len(directoryOnlyUser(t, s).RoleIds) != 2 || len(directorySingleRole(t, s).MemberIds) != 1 || s.db.MembershipRole.Query().CountX(s.ctx) != 2 {
		t.Fatal("重新分配后双向关系异常")
	}
}

// TestDirectoryBookRoleOwned 即使只是已结束的账套分配也不能改成通用关系。
func TestDirectoryBookRoleOwned(t *testing.T) {
	s, edit, id := bookMemberSample(t)
	s.memberPlan(edit.ID, edit.Data.RoleIds[0], time.Now().Add(-24*time.Hour))
	s.save(t, saveUser, edit, ErrInUse)
	if s.db.MembershipRole.GetX(s.ctx, id).Status != membershiprole.StatusDisabled {
		t.Fatal("业务分配的历史投影被重新激活")
	}
}

// TestDirectoryBookRolePresetConflict 预设异常时不能再维护共享角色成员或权限树。
func TestDirectoryBookRolePresetConflict(t *testing.T) {
	s, edit, _ := bookMemberSample(t)
	s.db.Role.Create().SetTenantID(1).SetCode("old_hr").SetName("HR专员").ExecX(s.ctx)
	s.save(t, saveUser, edit, ErrConflict)
	// 通用角色入口同样核验预设，不允许改写共享配置。
	change := memberRequest(edit.Data.RoleIds[0], nil)
	change.BookID, change.Mask = 1, []string{"permissionIds"}
	s.save(t, saveRole, change, ErrConflict)
}
