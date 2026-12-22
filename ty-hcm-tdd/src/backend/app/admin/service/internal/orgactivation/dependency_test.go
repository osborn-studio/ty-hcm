// 预约受理后新出现的岗位、成员关系或负责人失效也会阻断生效。
package orgactivation_test

import (
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
)

// TestLeader 预约中的负责人已被停用，不可将占位节点发布。
func TestLeader(t *testing.T) {
	f := setup(t)
	id := f.reserve("预约", 0)
	other := f.db.User.Create().SetTenantID(f.q.TenantID).SetUsername("inactive").SetStatus("DISABLED").SaveX(f.ctx)
	row := f.revision(id, f.q.Root, 0).SetLeaderID(int64(other.ID)).SaveX(f.ctx)
	expect(t, orgactivation.Sync(f.ctx, f.db, f.q.TenantID), orgactivation.ErrConflict)
	f.unapplied(row, id)
}

// disabling 原部门有效，新的停用变更今天到期。
func (f *fixture) disabling() uint32 {
	id := f.db.OrgUnit.Create().SetTenantID(f.q.TenantID).SetName("原部门").SetStatus("ON").SetParentID(f.q.Root).SaveX(f.ctx).ID
	f.revision(id, f.q.Root, -2).SetValidUntil(f.day(0)).SetAppliedAt(f.q.At.Add(-time.Hour)).ExecX(f.ctx)
	f.revision(id, f.q.Root, 0).SetStatus("OFF").ExecX(f.ctx)
	return id
}

// TestScheduledPosition 审批后出现的预约岗位不得被停用绕过。已过期段保留历史，不再阻断。
func TestScheduledPosition(t *testing.T) {
	f := setup(t)
	id := f.disabling()
	post := f.db.Position.Create().SetTenantID(f.q.TenantID).SetOrgUnitID(id).SetCode("POS").SetName("岗位").
		SetStatus("ON").SetStartAt(f.q.At.Add(72 * time.Hour)).SaveX(f.ctx)
	f.blocked(id)
	// 截止时段含起不含止。
	f.db.Position.UpdateOne(post).SetStartAt(f.q.At.Add(-time.Hour)).SetEndAt(f.q.At).ExecX(f.ctx)
	result, err := f.apply(f.q)
	expect(t, err, nil)
	if result.Applied != 1 {
		t.Fatal("已过期岗位不应阻断停用")
	}
	f.auditCount(1, 1)
}

// TestMemberLinks Holo 兼容旧归属与独立多组织关联均受保护。
func TestMemberLinks(t *testing.T) {
	f := setup(t)
	id := f.disabling()
	member := f.db.Membership.Query().OnlyX(f.ctx)
	link := f.db.MembershipOrgUnit.Create().SetTenantID(f.q.TenantID).SetOrgUnitID(id).SetMembershipID(member.ID).
		SetStatus("PENDING").SetStartAt(f.q.At.Add(24 * time.Hour)).SaveX(f.ctx)
	f.blocked(id)
	// 账套历史关联不能替代原 Holo 企业成员的直接归属。
	f.db.MembershipOrgUnit.UpdateOne(link).SetStatus("INACTIVE").ExecX(f.ctx)
	f.db.Membership.UpdateOne(member).SetOrgUnitID(id).ExecX(f.ctx)
	f.blocked(id)
}

// blocked 被拒的预约仍处于待核状态，不推进企业或目录版本。
func (f *fixture) blocked(id uint32) {
	f.t.Helper()
	_, err := f.apply(f.q)
	expect(f.t, err, orgactivation.ErrInUse)
	live := f.db.OrgUnit.GetX(f.ctx, id)
	pending := f.db.HcmOrgVersion.Query().Where(hcmorgversion.AppliedAtIsNil()).CountX(f.ctx)
	if live.Status == nil || *live.Status != "ON" || pending != 1 {
		f.t.Fatal("错误更新了原组织或待办状态")
	}
	f.auditCount(0, 0)
}
