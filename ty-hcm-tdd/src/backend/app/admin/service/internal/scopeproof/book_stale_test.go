// 本人范围事务读取时须确认会话尚未切换。
package scopeproof

import "testing"

// changedBook 第一次进入时有效，读取期间切换。
type changedBook struct{ reads int }

func (c *changedBook) Current(id int64) bool {
	c.reads++
	return c.reads == 1 && id > 0
}

// TestBookStale 读取完成前已经失效时不能把旧账套数据返给新上下文。
func TestBookStale(t *testing.T) {
	f := withScope(t)
	f.key.BookID = f.book
	f.key.Choice = &changedBook{}
	rows, err := Current(t.Context(), f.db, f.key)
	if err == nil || len(rows) > 0 {
		t.Fatal("切换后仍返回先前账套的成员范围")
	}
}
