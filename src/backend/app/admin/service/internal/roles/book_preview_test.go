// 切走再切回原账套，不复用上一次尚未提交的预览。
package roles

import "testing"

// selectedBook 账套标识相同，服务器为两次选择分配独立代次。
type selectedBook struct {
	bookChoice
	generation uint64
}

func (c selectedBook) Revision() uint64 { return c.generation }

// TestBookPreview 即便当前账号和账套相同，确认仍要求当前选择下的预览。
func TestBookPreview(t *testing.T) {
	s, a := postgresStore(t)
	a.SelectionEnabled = true
	a.Choice = selectedBook{bookChoice(a.BookID), 1}
	c := prepared(t, s, a, createInput("当班主管"))
	a.Choice = selectedBook{bookChoice(a.BookID), 2}
	_, err := s.Change(t.Context(), a, c)
	expect(t, err, ErrConflict)
	c = prepared(t, s, a, c)
	_, err = s.Change(t.Context(), a, c)
	expect(t, err, nil)
}
