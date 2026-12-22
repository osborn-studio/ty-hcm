// 角色以有效的成员授权、角色状态和平台扩展联合判定。
package identity

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"slices"
	"testing"
	"time"
)

// grant 插入显示名相似的角色，用稳定编码区分授权。
func (f fixture) grant(code, kind string, protected bool) uint32 {
	r := f.db.Role.Create().SetTenantID(f.tenantID).SetName("系统管理员" + rand.Text()).
		SetCode(code).SetStatus("ON").SetIsProtected(protected).SetType("TENANT").SaveX(f.ctx)
	f.db.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(f.tenantID)).
		SetNameKey(rand.Text()).SetKind(kind).SetState("ENABLED").SaveX(f.ctx)
	f.db.MembershipRole.Create().SetTenantID(f.tenantID).SetMembershipID(f.memberID).
		SetRoleID(r.ID).SetStatus("ACTIVE").SaveX(f.ctx)
	return r.ID
}

// allowed 当前凭据返回的角色应随生效状态立即变更。
func (f fixture) allowed(t *testing.T, tok Tokens, admin bool, codes ...string) {
	t.Helper()
	a, err := f.manager.Resolve(f.ctx, tok.Access)
	expect(t, err, nil)
	// 同一请求中管理员与稳定编码需要相符。
	if a.Admin != admin || !slices.Equal(a.Roles, codes) {
		t.Fatalf("权限与当前授权不一致，管理状态 %v，角色 %v", a.Admin, a.Roles)
	}
}

// TestMemberRoleAuthority 后台能力不依赖显示名，自定义角色可与预设共存。
func TestMemberRoleAuthority(t *testing.T) {
	f := newFixture(t)
	tok := f.login(t)
	f.grant("hcm:staff", "CUSTOM", false)
	f.allowed(t, tok, false, "hcm:staff")
	admin := f.grant("platform:admin", "PRESET", true)
	f.management(t)
	f.allowed(t, tok, true, "hcm:staff", "platform:admin")
	// 平台关闭、扩展关闭或企业错配后，旧令牌不继续放行。
	f.db.Role.UpdateOneID(admin).SetStatus("OFF").SaveX(f.ctx)
	f.allowed(t, tok, false, "hcm:staff")
	f.db.Role.UpdateOneID(admin).SetStatus("ON").SaveX(f.ctx)
	f.db.HcmRoleProfile.UpdateOneID(int64(admin)).SetState("DISABLED").SaveX(f.ctx)
	f.allowed(t, tok, false, "hcm:staff")
	f.db.HcmRoleProfile.UpdateOneID(int64(admin)).SetState("ENABLED").SetTenantID(int64(f.tenantID + 1)).SaveX(f.ctx)
	f.allowed(t, tok, false, "hcm:staff")
}

// TestMemberNoImpersonation 缺少受保护预设依据时即便编码碰撞也不得返回管理能力。
func TestMemberNoImpersonation(t *testing.T) {
	f := newFixture(t)
	tok := f.login(t)
	id := f.grant("platform:admin", "CUSTOM", false)
	f.allowed(t, tok, false)
	f.db.Role.UpdateOneID(id).SetIsProtected(true).SaveX(f.ctx)
	f.allowed(t, tok, false)
	// 恢复真实预设后再验证指派失效边界。
	f.db.HcmRoleProfile.UpdateOneID(int64(id)).SetKind("PRESET").SaveX(f.ctx)
	f.management(t)
	f.allowed(t, tok, true, "platform:admin")
	f.db.MembershipRole.Update().SetEndAt(time.Now().Add(-time.Second)).SaveX(f.ctx)
	f.allowed(t, tok, false)
}

// TestMemberInactive 停用成员只剩受限上下文，原角色不可继承。
func TestMemberInactive(t *testing.T) {
	f := newFixture(t)
	f.grant("platform:admin", "PRESET", true)
	f.management(t)
	tok := f.login(t)
	f.allowed(t, tok, true, "platform:admin")
	f.db.Membership.UpdateOneID(f.memberID).SetStatus("DISABLED").SaveX(f.ctx)
	f.allowed(t, tok, false)
	a, err := f.manager.Resolve(f.ctx, tok.Access)
	expect(t, err, nil)
	// 保留身份以支持安全退出，不保留成员访问范围。
	if a.MembershipID != 0 || a.UserID != f.userID {
		t.Fatal("失效成员保留了访问范围")
	}
}

// management 显式补齐正向用例的账套、授权与成员范围。
func (f fixture) management(t *testing.T) {
	scopetest.Grant(t, f.db, scopetest.Principal{Tenant: f.tenantID, User: f.userID, Member: f.memberID})
}
