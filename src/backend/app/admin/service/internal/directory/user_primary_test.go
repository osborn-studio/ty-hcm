// 选账版管理主兼岗和备注，不改变原版通用目录的岗位分配行为。
package directory

import (
	"strings"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
)

// primarySample 已有两岗对应本企业两组织，移除无关的通用角色。
func primarySample(t *testing.T) (orgSample, *Operation) {
	t.Helper()
	s, op := directoryUserSample(t)
	op.Workspace, op.BookID = true, 1
	op.Data.RoleIds = nil
	op.Data.PrimaryPositionId = op.Data.PositionIds[1]
	op.Data.Description = "临时管理两个门店"
	return s, op
}

// TestBookUserPrimaryFields 整笔开户验证主岗和备注，失败不写入用户和关系。
func TestBookUserPrimaryFields(t *testing.T) {
	s, op := primarySample(t)
	op.Data.PrimaryPositionId = 0
	s.save(t, saveUser, op, ErrInvalid)
	op.Data.PrimaryPositionId = 9999
	s.save(t, saveUser, op, ErrInvalid)
	op.Data.PrimaryPositionId = op.Data.PositionIds[1]
	op.Data.Description = strings.Repeat("店", 342)
	s.save(t, saveUser, op, ErrInvalid)
	op.Data.Description = "无效\x00备注"
	s.save(t, saveUser, op, ErrInvalid)
	// 未通过核准的开户不得留下半份账号。
	if s.db.User.Query().ExistX(s.ctx) || s.db.MembershipPosition.Query().ExistX(s.ctx) {
		t.Fatal("校验失败后仍写入账号或岗位")
	}
}

// primaryEdit 每次只模拟一项用户资料修改。
func primaryEdit(id uint32, path string) *Operation {
	return &Operation{ID: id, Workspace: true, BookID: 1, Admin: true, Mask: []string{path}, Data: &api.DirectoryItem{}}
}

// TestBookUserPrimaryMembership 切主岗只变更标记，分配关系编号和时段保持不变。
func TestBookUserPrimaryMembership(t *testing.T) {
	s, op := primarySample(t)
	id := s.save(t, saveUser, op, nil)
	before := s.db.MembershipPosition.Query().Order(membershipposition.ByID()).AllX(s.ctx)
	if len(before) != 2 || orgValue(before[0].IsPrimary) || !orgValue(before[1].IsPrimary) {
		t.Fatal("首次主岗不唯一")
	}
	change := primaryEdit(id, "primaryPositionId")
	change.Data.PrimaryPositionId = op.Data.PositionIds[0]
	s.save(t, saveUser, change, nil)
	after := s.db.MembershipPosition.Query().Order(membershipposition.ByID()).AllX(s.ctx)
	if len(after) != 2 || !orgValue(after[0].IsPrimary) || orgValue(after[1].IsPrimary) {
		t.Fatal("切换主岗未生效")
	}
	for i, r := range after {
		// 主兼岗互换不改原始分配批次。
		if before[i].ID != r.ID || !before[i].AssignedAt.Equal(*r.AssignedAt) {
			t.Fatal("重建了原岗位关系")
		}
	}
}

// TestBookUserSinglePrimary 单岗位可推断主岗，保留原主时可新增兼岗。
func TestBookUserSinglePrimary(t *testing.T) {
	s, op := primarySample(t)
	a, b := op.Data.PositionIds[0], op.Data.PositionIds[1]
	op.Data.PositionIds, op.Data.PrimaryPositionId = []uint32{b}, 0
	id := s.save(t, saveUser, op, nil)
	change := primaryEdit(id, "positionIds")
	change.Data.PositionIds = []uint32{a, b}
	s.save(t, saveUser, change, nil)
	row := s.db.MembershipPosition.Query().Where(membershipposition.IsPrimary(true)).OnlyX(s.ctx)
	if *row.PositionID != b {
		t.Fatal("新增兼岗时覆盖了原主岗")
	}
	// 清空岗位同步清除主岗。
	change.Data.PositionIds = nil
	s.save(t, saveUser, change, nil)
	if memberPositions(s.db, 1).ExistX(s.ctx) {
		t.Fatal("未清空岗位")
	}
}

// TestBookUserPositionWindow 已停用、未生效和到期岗位均不能选。
func TestBookUserPositionWindow(t *testing.T) {
	s, op := primarySample(t)
	id := op.Data.PrimaryPositionId
	now := time.Now().UTC()
	s.db.Position.UpdateOneID(id).SetEndAt(now).ExecX(s.ctx)
	s.save(t, saveUser, op, ErrForbidden)
	s.db.Position.UpdateOneID(id).ClearEndAt().SetStartAt(now.Add(time.Hour)).ExecX(s.ctx)
	s.save(t, saveUser, op, ErrForbidden)
	s.db.Position.UpdateOneID(id).ClearStartAt().SetStatus(position.StatusOff).ExecX(s.ctx)
	s.save(t, saveUser, op, ErrForbidden)
}

// TestBookUserHistoricalPrimary 不把原先已结束的岗位关系复活为新主岗。
func TestBookUserHistoricalPrimary(t *testing.T) {
	s, op := primarySample(t)
	id := s.save(t, saveUser, op, nil)
	old := s.db.MembershipPosition.Query().Where(membershipposition.IsPrimary(true)).OnlyX(s.ctx)
	s.db.MembershipPosition.UpdateOne(old).SetEndAt(time.Now().UTC()).ExecX(s.ctx)
	// 终止记录仍占用唯一键时受控拒绝，保留原始证据。
	change := primaryEdit(id, "primaryPositionId")
	change.Data.PrimaryPositionId = op.Data.PositionIds[0]
	s.save(t, saveUser, change, ErrInUse)
	if r := s.db.MembershipPosition.GetX(s.ctx, old.ID); !orgValue(r.IsPrimary) || r.EndAt == nil {
		t.Fatal("覆盖历史主岗")
	}
}

// TestBookUserLimited 权限不足时不得通过主岗掩码改写关系，旧模式禁止新增字段掩码。
func TestBookUserLimited(t *testing.T) {
	s, op := primarySample(t)
	id := s.save(t, saveUser, op, nil)
	change := primaryEdit(id, "primaryPositionId")
	change.Data.PrimaryPositionId = op.Data.PositionIds[0]
	change.Admin = false
	s.save(t, saveUser, change, ErrForbidden)
	change.Admin, change.BookID = true, 0
	s.save(t, saveUser, change, ErrInvalid)
	change.Mask = []string{"description"}
	change.Data = &api.DirectoryItem{Description: "不支持"}
	s.save(t, saveUser, change, ErrInvalid)
}

// TestBookUserPrimaryHidden 未持有岗位查看资格时主岗也不能泄露。
func TestBookUserPrimaryHidden(t *testing.T) {
	row := &api.DirectoryItem{PositionIds: []uint32{1, 2}, PrimaryPositionId: 2}
	redactItems([]*api.DirectoryItem{row}, []string{"directory:user:read"})
	if row.PrimaryPositionId != 0 || len(row.PositionIds) > 0 {
		t.Fatal("无权查看的主岗仍可见")
	}
}
