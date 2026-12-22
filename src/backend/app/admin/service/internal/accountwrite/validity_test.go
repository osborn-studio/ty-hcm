// 有效身份测试覆盖成员状态、成员有效期及企业可用性。
package accountwrite

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// TestAccountChangeRejectsInvalidMembership 非有效成员不能改变账号或人员关联。
func TestAccountChangeRejectsInvalidMembership(t *testing.T) {
	cases := map[string]func(*ent.MembershipUpdateOne){
		"成员停用":  func(u *ent.MembershipUpdateOne) { u.SetStatus(membership.StatusDisabled) },
		"成员未开始": func(u *ent.MembershipUpdateOne) { u.SetStartAt(at.Add(day)) },
		"成员已结束": func(u *ent.MembershipUpdateOne) { u.SetEndAt(at) },
	}
	for name, invalidate := range cases {
		t.Run(name, func(t *testing.T) { testInvalidMembership(t, invalidate) })
	}
}

// testInvalidMembership 对独立账号设置一种无效成员状态并核验无写入。
func testInvalidMembership(t *testing.T, invalidate func(*ent.MembershipUpdateOne)) {
	t.Helper()
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	update := c.Membership.UpdateOneID(s.member.ID)
	invalidate(update)
	update.ExecX(sysContext(t))
	before := snapshot(t, c)
	_, err := apply(t, c, actionInput(s, "DISABLE"), true)
	expect(t, err, ErrInvalid)
	expectSame(t, before, snapshot(t, c))
	checkState(t, c, s.user.ID, user.StatusNormal, 1, time.Time{})
}

// TestAccountChangeRejectsUnavailableTenant 企业不可用时不办理既有账号。
func TestAccountChangeRejectsUnavailableTenant(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	c.Tenant.UpdateOneID(s.tenant.ID).SetStatus(tenant.StatusOff).ExecX(sysContext(t))
	before := snapshot(t, c)
	_, err := apply(t, c, actionInput(s, "DISABLE"), true)
	expect(t, err, ErrForbidden)
	expectSame(t, before, snapshot(t, c))
	checkState(t, c, s.user.ID, user.StatusNormal, 1, time.Time{})
}
