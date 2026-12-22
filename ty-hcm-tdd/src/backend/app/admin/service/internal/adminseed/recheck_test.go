// 复核首名管理员的实际可用性，禁止将失效平台身份接入新账套。
package adminseed

import (
	"testing"
	"time"
)

// TestAdminSeedLockedIdentity 企业或预设失效、账号暂时锁定时均不能成功授权。
func TestAdminSeedLockedIdentity(t *testing.T) {
	for _, kind := range []string{"tenant", "user", "preset"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			ctx := sysContext(t)
			// 保留 ON、NORMAL、ENABLED 状态，仅改变决定是否可用的额外条件。
			switch kind {
			case "tenant":
				f.client.Tenant.UpdateOneID(f.tenant.ID).SetExpiredAt(time.Now().Add(-time.Hour)).ExecX(ctx)
			case "user":
				f.client.User.UpdateOneID(f.user.ID).SetLockedUntil(time.Now().Add(time.Hour)).ExecX(ctx)
			case "preset":
				f.client.HcmRoleProfile.UpdateOneID(int64(f.role.ID)).SetArchivedAt(time.Now()).ExecX(ctx)
			}
			_, err := f.seed(t, f.input(), true)
			expect(t, err, ErrForbidden)
		})
	}
}
