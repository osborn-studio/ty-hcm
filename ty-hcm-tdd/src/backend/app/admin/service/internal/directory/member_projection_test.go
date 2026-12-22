// 既有账套分配不会因用户或角色页修改通用集合而被撤销。
package directory

import (
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
)

// memberRequest 构造真实目录编辑所需的当前双读写权限。
func memberRequest(uid uint32, roles []uint32) *Operation {
	return &Operation{ID: uid, Workspace: true, Admin: true, Mask: []string{"roleIds"}, Data: &api.DirectoryItem{RoleIds: roles},
		Codes: []string{"directory:user:read", "directory:user:write", "directory:role:read", "directory:role:write"}}
}

// memberPlan 通过同一企业成员标识装入历史、当前或预约分配。
func (s orgSample) memberPlan(uid, rid uint32, start time.Time) {
	start = start.UTC()
	at := s.db.Membership.Query().Where(membership.UserID(uid)).OnlyIDX(s.ctx)
	s.db.HcmAssignment.Create().SetTenantID(1).SetBookID(1).SetRoleID(int64(rid)).
		SetMembershipID(int64(at)).SetAssignedBy(9).SetReason("按账套授权").SetValidFrom(start).
		SetValidUntil(start.Add(4 * time.Hour)).ExecX(s.ctx)
}

// TestHoloMembersProjection 修改其他角色允许，删除或覆盖账套投影拒绝。
func TestHoloMembersProjection(t *testing.T) {
	s, op := directoryUserSample(t)
	uid := s.save(t, saveUser, op, nil)
	id := op.Data.RoleIds[0]
	s.memberPlan(uid, id, time.Now().Add(-time.Hour))
	s.save(t, saveUser, memberRequest(uid, []uint32{id}), nil)
	s.save(t, saveUser, memberRequest(uid, nil), ErrInUse)
	// 角色成员及用户两向依旧可以回读这条投影。
	if len(directoryOnlyUser(t, s).RoleIds) != 1 || len(directorySingleRole(t, s).MemberIds) != 1 {
		t.Fatal("有效角色投影被覆盖")
	}
}

// TestHoloMembersPending 未来分配尚未生效且投影缺失时，不能从通用入口提前添加。
func TestHoloMembersPending(t *testing.T) {
	s, op := directoryUserSample(t)
	roles := op.Data.RoleIds
	op.Data.RoleIds = nil
	uid := s.save(t, saveUser, op, nil)
	s.memberPlan(uid, roles[0], time.Now().Add(time.Hour))
	s.save(t, saveUser, memberRequest(uid, roles), ErrInUse)
	if len(directoryOnlyUser(t, s).RoleIds) != 0 {
		t.Fatal("提前建立通用角色")
	}
	// 已过期分配也不阻止修改其他角色。
	s.memberPlan(uid, roles[0], time.Now().Add(-24*time.Hour))
	s.save(t, saveUser, memberRequest(uid, roles[1:]), nil)
}
