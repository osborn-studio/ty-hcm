// 管理时段身份验收：账号、凭据、失效版本、成员及成员角色关系均须真实有效。
package adminscope_test

import (
	"crypto/rand"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// identityCase 以一种方式破坏当前管理员的身份前提。
type identityCase struct {
	name   string                   // 用例名
	broken func(f *timelineFixture) // 破坏方式
}

// identityCases 覆盖账号、凭据、失效版本、成员和成员角色关系的失效形态。
var identityCases = []identityCase{
	{name: "账号已停用", broken: func(f *timelineFixture) {
		f.client.User.UpdateOneID(f.user).SetStatus("DISABLED").ExecX(f.system())
	}},
	{name: "账号已删除", broken: func(f *timelineFixture) {
		f.client.User.UpdateOneID(f.user).SetDeletedAt(at).ExecX(f.system())
	}},
	{name: "账号已锁定", broken: func(f *timelineFixture) {
		f.client.User.UpdateOneID(f.user).SetLockedUntil(hour(1)).ExecX(f.system())
	}},
	{name: "主凭据缺失", broken: func(f *timelineFixture) {
		f.client.UserCredential.Delete().Where(usercredential.UserIDEQ(f.user)).ExecX(f.system())
	}},
	{name: "主凭据已停用", broken: func(f *timelineFixture) {
		f.client.UserCredential.Update().Where(usercredential.UserIDEQ(f.user)).SetStatus(usercredential.StatusDisabled).ExecX(f.system())
	}},
	{name: "凭据不是主认证", broken: func(f *timelineFixture) {
		f.client.UserCredential.Update().Where(usercredential.UserIDEQ(f.user)).SetIsPrimary(false).ExecX(f.system())
	}},
	{name: "凭据登录名不符", broken: func(f *timelineFixture) {
		f.client.UserCredential.Update().Where(usercredential.UserIDEQ(f.user)).SetIdentifier(rand.Text()).ExecX(f.system())
	}},
	{name: "失效版本缺失", broken: func(f *timelineFixture) {
		f.client.HcmAccountEpoch.DeleteOneID(int64(f.user)).ExecX(f.system())
	}},
	{name: "成员已停用", broken: func(f *timelineFixture) {
		f.client.Membership.UpdateOneID(f.member).SetStatus("DISABLED").ExecX(f.system())
	}},
	{name: "成员已删除", broken: func(f *timelineFixture) {
		f.client.Membership.UpdateOneID(f.member).SetDeletedAt(at).ExecX(f.system())
	}},
	{name: "成员已到期", broken: func(f *timelineFixture) {
		f.client.Membership.UpdateOneID(f.member).SetEndAt(at).ExecX(f.system())
	}},
	{name: "成员角色缺失", broken: func(f *timelineFixture) {
		f.client.MembershipRole.Delete().Where(membershiprole.MembershipIDEQ(f.member)).ExecX(f.system())
	}},
	{name: "成员角色已停用", broken: func(f *timelineFixture) {
		f.client.MembershipRole.Update().Where(membershiprole.MembershipIDEQ(f.member)).SetStatus(membershiprole.StatusDisabled).ExecX(f.system())
	}},
	{name: "成员角色已删除", broken: func(f *timelineFixture) {
		f.client.MembershipRole.Update().Where(membershiprole.MembershipIDEQ(f.member)).SetDeletedAt(at).ExecX(f.system())
	}},
	{name: "成员角色已到期", broken: func(f *timelineFixture) {
		f.client.MembershipRole.Update().Where(membershiprole.MembershipIDEQ(f.member)).SetEndAt(at).ExecX(f.system())
	}},
}

// TestTimelineIdentity 任一当前身份条件失效时，已有及预约分配都不能继续提供管理覆盖。
func TestTimelineIdentity(t *testing.T) {
	each(t, identityCases, func(c identityCase) string { return c.name }, func(t *testing.T, c identityCase) {
		f := newTimeline(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.broken(f)
		got, err := f.timeline()
		expect(t, err, nil)
		// 身份前提不完整时不得保留当前或未来覆盖。
		if len(got) != 0 {
			t.Fatalf("身份失效仍产生覆盖 %+v", got)
		}
	})
}
