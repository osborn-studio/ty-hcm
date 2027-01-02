// 按编号批量取账号与单个读取使用同一范围。
package accountdirectory

import "testing"

// TestPick 只返回本账套可见的账号，内容与单个读取相同，空编号不报错。
func TestPick(t *testing.T) {
	f := newFixture(t)
	other := f.addAdditionalBook(t, "book-pick", "ENABLED")
	mine := f.addAccount(t, accountSpec{username: "mine", realname: "林一", epoch: true})
	hidden := f.addAccount(t, accountSpec{username: "hidden", realname: "张三", epoch: true})
	stopped := f.addAccount(t, accountSpec{username: "stopped", realname: "王五", status: "DISABLED", epoch: true})
	f.addAccountEvent(t, mine, f.book, "ACCOUNT_CREATE")
	f.addAccountEvent(t, stopped, f.book, "ACCOUNT_CREATE")
	f.addAccountEvent(t, hidden, other, "ACCOUNT_CREATE")
	f.addBinding(t, bindingInput{account: mine, person: "key", bound: f.at})
	rows, err := Pick(f.ctx, f.db, f.scope(), []uint32{mine.user.ID, hidden.user.ID, stopped.user.ID, 9999})
	expectError(t, err, nil)
	// 其他账套的账号和不存在的编号都不出现。
	if len(rows) != 2 || rows[stopped.user.ID].Status != "DISABLED" {
		t.Fatalf("批量范围错误：%+v", rows)
	}
	one, err := One(f.ctx, f.db, f.scope(), mine.user.ID)
	expectError(t, err, nil)
	if got := rows[mine.user.ID]; got.PersonKey != "key" || got.Realname != one.Realname || got.BindingID != one.BindingID || got.Epoch != one.Epoch {
		t.Fatalf("批量内容与单个读取不同：%+v", got)
	}
	rows, err = Pick(f.ctx, f.db, f.scope(), nil)
	expectError(t, err, nil)
	if len(rows) != 0 {
		t.Fatal("没有编号时返回了账号")
	}
	// 缺少范围时不查询。
	_, err = Pick(f.ctx, f.db, Scope{}, []uint32{mine.user.ID})
	expectError(t, err, ErrInvalid)
}
