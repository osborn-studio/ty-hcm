// 管理时段隔离验收：跨企业证据、异常关联及调用方事务可见性。
package adminscope_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// foreignSeed 在另一企业建立完整管理员证据，随后恢复原夹具身份。
func foreignSeed(f *timelineFixture) {
	original := *f.fixture
	org := f.client.Tenant.Create().SetCode(rand.Text()).SetName("另一合成企业").SetStatus("ON").SaveX(f.system())
	u := f.client.User.Create().SetTenantID(org.ID).SetUsername(rand.Text()).SetStatus("NORMAL").SaveX(f.system())
	m := f.client.Membership.Create().SetTenantID(org.ID).SetUserID(u.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(f.system())
	r := f.client.Role.Create().SetTenantID(org.ID).SetName("系统管理员").SetCode("platform:admin").
		SetType(role.TypeTenant).SetStatus(role.StatusOn).SetIsProtected(true).SaveX(f.system())
	f.client.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(org.ID)).SetNameKey("系统管理员").
		SetKind("PRESET").SetState("ENABLED").ExecX(f.system())
	f.tenant, f.user, f.member, f.role = org.ID, u.ID, m.ID, r.ID
	f.join()
	f.linkRole(r.ID)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
	*f.fixture = original
}

// TestTimelineCrossTenant 另一企业即使证据完整也不能补足本企业管理时段。
func TestTimelineCrossTenant(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{})
	foreignSeed(f)
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, at, at.Add(day))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestTimelineMembershipRoleMismatch 成员角色关系指向其他角色时不能沿用原分配。
func TestTimelineMembershipRoleMismatch(t *testing.T) {
	f := newTimeline(t)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
	other := f.client.Role.Create().SetTenantID(f.tenant).SetName("其他角色").SetCode("hcm:custom:" + rand.Text()).
		SetType(role.TypeTenant).SetStatus(role.StatusOn).SaveX(f.system())
	f.client.MembershipRole.Update().SetRoleID(other.ID).ExecX(f.system())
	got, err := f.timeline()
	expect(t, err, nil)
	if len(got) != 0 {
		t.Fatalf("角色关系不匹配仍产生覆盖 %+v", got)
	}
}

// TestTimelineAmbiguousBinding 同一时刻多条有效人员关联构成身份歧义，所有分配均不可用。
func TestTimelineAmbiguousBinding(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	_, err := f.db.ExecContext(f.system(), "DROP INDEX ux_hcm_binding_current")
	expect(t, err, nil)
	first := f.bindingAt(at.Add(-day), false)
	f.bindingAt(at.Add(-time.Hour), false)
	f.seed(b, chain{binding: &first})
	got, err := f.timeline()
	expect(t, err, nil)
	if len(got) != 0 {
		t.Fatalf("重叠关联仍产生覆盖 %+v", got)
	}
}

// TestTimelineTransaction 使用调用方事务客户端读取其未提交修订，回滚不影响既有数据。
func TestTimelineTransaction(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	e := f.seed(b, chain{})
	tx, err := f.client.Tx(f.system())
	expect(t, err, nil)
	tx.Client().HcmGrant.UpdateOneID(e.grant.ID).SetValidUntil(hour(3)).ExecX(f.system())
	got, err := adminscope.Timeline(f.system(), tx.Client(), f.tenant, at)
	expect(t, err, nil)
	expect(t, tx.Rollback(), nil)
	want := []continuity.Window{f.cover(b, f.actor, at, hour(3))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}
