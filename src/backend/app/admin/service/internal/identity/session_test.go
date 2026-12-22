// 会话轮换、过期、换绑与退出测试，仅使用临时账号。
package identity

import (
	"context"
	"testing"
	"time"
)

// dead 验证访问和续期双向失效。
func (f fixture) dead(t *testing.T, tok Tokens) {
	t.Helper()
	_, err := f.manager.Resolve(f.ctx, tok.Access)
	expect(t, err, ErrUnauthenticated)
	_, err = f.manager.Refresh(f.ctx, tok.Refresh)
	expect(t, err, ErrUnauthenticated)
}

// TestSessionAnonymousContext 匿名调用者没有平台上下文，身份管理器须自行建立受限查询。
func TestSessionAnonymousContext(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tok, err := f.manager.Login(ctx, f.name, f.encrypt(t, f.secret))
	expect(t, err, nil)
	// 认证内部查询须自行确定登录企业。
	a, err := f.manager.Resolve(ctx, tok.Access)
	expect(t, err, nil)
	// 防止匿名读取导致身份丢失。
	if a.UserID != f.userID {
		t.Fatal("账号上下文错误")
	}
}

// TestSessionLogout 独立登录退出、轮换和重启。
func TestSessionLogout(t *testing.T) {
	f := newFixture(t)
	one, two := f.login(t), f.login(t)
	expect(t, f.manager.Logout(f.ctx, one.Access), nil)
	f.dead(t, one)
	// 另一次登录仍可刷新。
	renewed, err := f.manager.Refresh(f.ctx, two.Refresh)
	expect(t, err, nil)
	f.dead(t, two)
	_, err = f.manager.Resolve(f.ctx, renewed.Access)
	expect(t, err, nil)
	// 进程重建不得继承窗口。
	f.manager = New(f.db, f.key)
	f.dead(t, renewed)
}

// TestSessionExpiry 精确到期时间不可续用，访问到期后仍可在续期时限内轮换。
func TestSessionExpiry(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	f.manager.now = func() time.Time { return now }
	first := f.login(t)
	now = now.Add(time.Duration(first.ExpiresIn) * time.Second)
	_, err := f.manager.Resolve(f.ctx, first.Access)
	expect(t, err, ErrUnauthenticated)
	// 续期后旧令牌不能再用，新令牌在其截止点也失效。
	refreshed, err := f.manager.Refresh(f.ctx, first.Refresh)
	expect(t, err, nil)
	now = now.Add(time.Duration(refreshed.RefreshExpiresIn) * time.Second)
	f.dead(t, refreshed)
}

// TestSessionRevoked 整账号停用、重启与重新启用不恢复任何旧会话。
func TestSessionRevoked(t *testing.T) {
	f := newFixture(t)
	first, second := f.login(t), f.login(t)
	f.db.User.UpdateOneID(f.userID).SetStatus("DISABLED").SaveX(f.ctx)
	f.dead(t, first)
	// 已恢复状态仍须重新认证，所有旧版本均失效。
	f.db.HcmAccountEpoch.UpdateOneID(int64(f.userID)).AddVersion(1).SaveX(f.ctx)
	f.db.User.UpdateOneID(f.userID).SetStatus("NORMAL").SaveX(f.ctx)
	f.dead(t, first)
	f.dead(t, second)
	f.login(t)
}

// TestSessionBinding 原人员关联结束或换绑，另一自然人不得取得旧会话。
func TestSessionBinding(t *testing.T) {
	f := newFixture(t)
	prior := f.db.HcmPersonBinding.Create().SetUserID(int64(f.userID)).SetPersonKey("former").SetEvidenceRef("approved").SaveX(f.ctx)
	first := f.login(t)
	// 即使绑定被更新而版本尚未反映，也拒绝旧令牌。
	f.db.HcmPersonBinding.UpdateOneID(prior.ID).SetEndedAt(time.Now()).SaveX(f.ctx)
	f.db.HcmPersonBinding.Create().SetUserID(int64(f.userID)).SetPersonKey("next").SetEvidenceRef("approved").SaveX(f.ctx)
	f.dead(t, first)
	f.login(t)
}

// TestSessionRefreshRace 并发重复刷新只接受一个结果。
func TestSessionRefreshRace(t *testing.T) {
	f := newFixture(t)
	tok := f.login(t)
	ok := make(chan bool, 2)
	// 两个请求竞争同一刷新权。
	for range 2 {
		go func() {
			_, err := f.manager.Refresh(f.ctx, tok.Refresh)
			ok <- err == nil
		}()
	}
	// 只更换一次，不恢复旧令牌。
	first, second := <-ok, <-ok
	if first == second {
		t.Fatal("刷新未互斥")
	}
	f.dead(t, tok)
}
