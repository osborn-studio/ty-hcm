// 连续读取期间发生身份变化的回归。
package identity

import (
	"context"
	"crypto/rand"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestLoginEpochChanged 模拟核验凭据时整账号被撤销，未完成的登录不可跨越失效点。
func TestLoginEpochChanged(t *testing.T) {
	f := newFixture(t)
	revoked := false
	f.db.HcmAccountEpoch.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(ctx, q)
			// 首次取得版本后推进一次版本。
			if err == nil && !revoked {
				revoked = true
				f.db.HcmAccountEpoch.UpdateOneID(int64(f.userID)).AddVersion(1).SaveX(f.ctx)
			}
			return v, err
		})
	}))
	_, err := f.manager.Login(f.ctx, f.name, f.encrypt(t, f.secret))
	expect(t, err, ErrUnauthenticated)
	f.login(t)
}

// TestLoginDuplicateUsername 同名用户缺少明确企业选择时不得猜测归属。
func TestLoginDuplicateUsername(t *testing.T) {
	f := newFixture(t)
	other := f.db.Tenant.Create().SetCode(rand.Text()).SetName(rand.Text()).SetStatus("ON").SaveX(f.ctx)
	f.db.User.Create().SetTenantID(other.ID).SetUsername(f.name).SetStatus("NORMAL").SaveX(f.ctx)
	_, err := f.manager.Login(f.ctx, f.name, f.encrypt(t, f.secret))
	expect(t, err, ErrUnauthenticated)
}

// TestSessionTenantDisabled 企业停用后旧窗口不保留对应权限。
func TestSessionTenantDisabled(t *testing.T) {
	f := newFixture(t)
	tok := f.login(t)
	f.db.Tenant.UpdateOneID(f.tenantID).SetStatus("OFF").SaveX(f.ctx)
	f.dead(t, tok)
}

// TestSessionCredentialsReplaced 重置凭据不能使原窗口继续办理。
func TestSessionCredentialsReplaced(t *testing.T) {
	f := newFixture(t)
	tok := f.login(t)
	f.db.UserCredential.Update().SetCredential(rand.Text()).SaveX(f.ctx)
	f.dead(t, tok)
}
