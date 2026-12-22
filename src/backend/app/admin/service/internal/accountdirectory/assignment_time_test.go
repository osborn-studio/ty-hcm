// 角色名称、分页及总数必须使用相同时点和账套。
package accountdirectory

import (
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"testing"
	"time"
)

// schedule 在当前账套建立有明确人员绑定的预约分配。
func (f *fixture) schedule(t *testing.T, a account, rid uint32) int64 {
	t.Helper()
	b := f.addBinding(t, bindingInput{account: a, person: "key", bound: f.at})
	tx, err := f.db.Tx(f.ctx)
	expectError(t, err, nil)
	defer cleanup.Finish(tx.Rollback)
	id, err := memberwrite.Apply(f.ctx, tx, memberwrite.Input{TenantID: int64(f.tenant.ID), BookID: f.book.ID, RoleID: int64(rid),
		MembershipID: int64(a.member.ID), BindingID: b.ID, ActorID: 1, At: f.at, From: f.at.Add(time.Hour), Until: f.at.Add(4 * time.Hour), Reason: "测试预约"})
	expectError(t, err, nil)
	expectError(t, tx.Commit(), nil)
	return id
}

// TestScheduledDirectory 生效前、有效时、到期时，筛选与详情使用同一实效。
func TestScheduledDirectory(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "scheduled", epoch: true})
	role := f.addRole(t, "预约", "ON", "ENABLED")
	id := f.schedule(t, a, role.ID)
	assertRoleAbsent(t, f, role.ID)
	assertNoCurrentRole(t, f, a)
	// 投影仍为预约，真实分配已经生效。
	f.at = f.at.Add(time.Hour)
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{RoleID: role.ID})
	expectError(t, err, nil)
	if total != 1 || len(rows) != 1 || len(rows[0].Roles) != 1 || rows[0].Roles[0] != "预约" {
		t.Fatal("预约已生效但角色筛选或名称缺失")
	}
	// 以后撤销不等于现在撤销。
	f.db.HcmAssignment.UpdateOneID(id).SetRevokedAt(f.at.Add(time.Hour)).ExecX(f.ctx)
	f.at = f.at.Add(time.Hour)
	assertRoleAbsent(t, f, role.ID)
	assertNoCurrentRole(t, f, a)
}

// TestRevokedDirectory 历史投影仍启用，也不能显示已撤销的普通角色。
func TestRevokedDirectory(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "revoked", epoch: true})
	role := f.addRole(t, "历史", "ON", "ENABLED")
	id := f.schedule(t, a, role.ID)
	f.at = f.at.Add(time.Hour)
	f.db.MembershipRole.Update().SetStatus("ACTIVE").ExecX(f.ctx)
	f.db.HcmAssignment.UpdateOneID(id).SetRevokedAt(f.at).ExecX(f.ctx)
	assertRoleAbsent(t, f, role.ID)
	assertNoCurrentRole(t, f, a)
}
