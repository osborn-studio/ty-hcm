// 失败切换保留合法会话，成功切换淘汰旧代次。
package identity

import "testing"

// TestOrgUXBookScopeRotation 验证失败、成功、撤销后的唯一候选必须重选。
func TestOrgUXBookScopeRotation(t *testing.T) {
	f := selectFixture(t)
	f.management(t)
	token := f.login(t)
	options := f.bookActor(t, token).Books
	selected := f.pickBook(t, token, options[0].ID)
	before := f.bookActor(t, selected)
	_, err := f.manager.SelectBook(f.ctx, selected.Access, options[1].ID+100)
	expect(t, err, ErrBookForbidden)
	if !before.ContextCurrent() || f.bookActor(t, selected).BookID != before.BookID {
		t.Fatal("失败切换破坏原范围")
	}
	verifySwitched(t, f, selected, before)
}
