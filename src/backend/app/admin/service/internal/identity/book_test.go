// 会话维度选择账套，验证权限生效、凭据轮换与并发隔离。
package identity

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
)

// selectFixture 独立身份含一个受保护管理角色。
func selectFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	f.manager.EnableBookSelection()
	f.grant("platform:admin", "PRESET", true)
	f.management(t)
	return f
}

// bookActor 通过当前凭据重新获取候选与已选账套。
func (f fixture) bookActor(t *testing.T, tok Tokens) Actor {
	t.Helper()
	a, err := f.manager.Resolve(f.ctx, tok.Access)
	expect(t, err, nil)
	if !a.SelectionEnabled {
		t.Fatal("选账模式未启用")
	}
	return a
}

// TestBookSingle 首次唯一候选直达，无授权账号只能受限登录。
func TestBookSingle(t *testing.T) {
	f := selectFixture(t)
	tok := f.login(t)
	a := f.bookActor(t, tok)
	if len(a.Books) != 1 || a.BookID != a.Books[0].ID || !a.Admin || !a.ContextCurrent() || a.MustReselect {
		t.Fatal("唯一有效账套未自动选择")
	}
	// 撤销后重新读取不得保留任何当前账套。
	f.db.HcmBook.Update().SetStatus("DISABLED").ExecX(f.ctx)
	limited := f.bookActor(t, tok)
	if limited.Admin || limited.BookID != 0 || len(limited.Books) != 0 || a.ContextCurrent() {
		t.Fatal("撤权后仍可继续使用账套")
	}
	_, err := f.manager.SelectBook(f.ctx, tok.Access, a.BookID)
	expect(t, err, ErrBookForbidden)
}

// TestBookRotation 待选、切换、续期和另一个登录不会共享选中值。
func TestBookRotation(t *testing.T) {
	f := selectFixture(t)
	f.management(t)
	one, two := f.login(t), f.login(t)
	pending := f.bookActor(t, one)
	if pending.BookID != 0 || pending.Admin || len(pending.Books) != 2 || pending.ManagementState != "SELECTION_REQUIRED" {
		t.Fatal("多候选被自动放行")
	}
	first := pending.Books[0].ID
	selected := f.pickBook(t, one, first)
	// 续期不会改变所选账套或影响其他登录。
	current := f.bookActor(t, selected)
	renewed, err := f.manager.Refresh(f.ctx, selected.Refresh)
	expect(t, err, nil)
	if !current.ContextCurrent() || f.bookActor(t, renewed).BookID != first || f.bookActor(t, two).BookID != 0 {
		t.Fatal("不同会话选账互串")
	}
	verifySwitched(t, f, renewed, current)
}

// pickBook 验证签发新凭据后旧凭据同步失效。
func (f fixture) pickBook(t *testing.T, one Tokens, first int64) Tokens {
	t.Helper()
	selected, err := f.manager.SelectBook(f.ctx, one.Access, first)
	expect(t, err, nil)
	f.dead(t, one)
	return selected
}

// verifySwitched 新选择后旧上下文失效，撤销时不能自动切回剩余账套。
func verifySwitched(t *testing.T, f fixture, token Tokens, old Actor) {
	t.Helper()
	target := old.Books[1].ID
	next, err := f.manager.SelectBook(f.ctx, token.Access, target)
	expect(t, err, nil)
	f.dead(t, token)
	if old.ContextCurrent() || f.bookActor(t, next).BookID != target {
		t.Fatal("切换没有淘汰旧上下文")
	}
	f.db.HcmBook.Update().Where(hcmbook.ID(target)).SetStatus("DISABLED").ExecX(f.ctx)
	a := f.bookActor(t, next)
	if !a.MustReselect || a.BookID != 0 || len(a.Books) != 1 || a.Admin {
		t.Fatal("撤销后未要求重新选择")
	}
	// 再次请求不能自动恢复原账套。
	if f.bookActor(t, next).BookID != 0 {
		t.Fatal("下一次访问自动选账")
	}
}

// TestBookDeadline 新凭据保持登录绝对截止，不得把续期凭据用于切换。
func TestBookDeadline(t *testing.T) {
	f := selectFixture(t)
	now := time.Now().UTC()
	f.manager.now = func() time.Time { return now }
	first := f.login(t)
	id := f.bookActor(t, first).BookID
	_, err := f.manager.SelectBook(f.ctx, first.Refresh, id)
	expect(t, err, ErrUnauthenticated)
	now = now.Add(2 * time.Minute)
	selected, err := f.manager.SelectBook(f.ctx, first.Access, id)
	expect(t, err, nil)
	if selected.RefreshExpiresIn != first.RefreshExpiresIn-120 {
		t.Fatal("切换延长登录期限")
	}
}
