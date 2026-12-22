// 已确认的预约分配到达起始时刻后，无须人为切换平台投影。
package identity

import (
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"testing"
	"time"
)

// scheduleRole 通过真实成员办理函数建立处于预约状态的角色。
func (f fixture) scheduleRole(t *testing.T, at time.Time) int64 {
	t.Helper()
	rid := f.grant("hcm:scheduled", "CUSTOM", false)
	b := f.db.HcmBook.Create().SetTenantID(int64(f.tenantID)).SetCode("sched").
		SetName("排班测试").SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(f.ctx)
	bind := f.db.HcmPersonBinding.Create().SetUserID(int64(f.userID)).SetPersonKey("person").SetEvidenceRef("ref").SetBoundAt(at).SaveX(f.ctx)
	// 已核准时间比预约生效时间早一分钟。
	tx, err := f.db.Tx(f.ctx)
	expect(t, err, nil)
	defer cleanup.Finish(tx.Rollback)
	id, err := memberwrite.Apply(f.ctx, tx, memberwrite.Input{TenantID: int64(f.tenantID), BookID: b.ID, RoleID: int64(rid),
		MembershipID: int64(f.memberID), BindingID: bind.ID, ActorID: 1, At: at, From: at.Add(time.Minute), Until: at.Add(3 * time.Minute), Reason: "测试预约"})
	expect(t, err, nil)
	expect(t, tx.Commit(), nil)
	return id
}

// TestScheduledIdentity 在原会话内跨过开始和提前撤销时点。
func TestScheduledIdentity(t *testing.T) {
	f := newFixture(t)
	at := time.Now().UTC().Truncate(time.Second)
	id := f.scheduleRole(t, at)
	f.manager.now = func() time.Time { return at }
	token := f.login(t)
	f.allowed(t, token, false)
	// 开始时刻算有效，预约状态本身不应阻止已核准分配生效。
	at = at.Add(time.Minute)
	f.allowed(t, token, false, "hcm:scheduled")
	f.db.HcmAssignment.UpdateOneID(id).SetRevokedAt(at.Add(time.Minute)).ExecX(f.ctx)
	at = at.Add(time.Minute)
	f.allowed(t, token, false)
}

// TestAssignmentGap 平台关联覆盖的两个分配间有空档，不得显示为连续的角色。
func TestAssignmentGap(t *testing.T) {
	f := newFixture(t)
	at := time.Now().UTC().Truncate(time.Second)
	id := f.scheduleRole(t, at)
	f.manager.now = func() time.Time { return at }
	f.db.MembershipRole.Update().SetStatus("ACTIVE").SetStartAt(at).ExecX(f.ctx)
	token := f.login(t)
	f.allowed(t, token, false)
	at = at.Add(time.Minute)
	f.allowed(t, token, false, "hcm:scheduled")
	// 撤销时刻未更新平台投影，也应立即消失。
	f.db.HcmAssignment.UpdateOneID(id).SetRevokedAt(at).ExecX(f.ctx)
	f.allowed(t, token, false)
}
