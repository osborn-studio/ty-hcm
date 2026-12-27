// 离职确认的授权节点与普通派发分离。
package per

import "testing"

// TestPER0051Catalog 单独授权，只读核准的原单内容。
func TestPER0051Catalog(t *testing.T) {
	s, ok := personnelCatalog("confirm_exit")
	if !ok || s.state != "READY" || s.flow != "confirm" || s.node != "execute" || s.fields["term"] != "read" {
		t.Fatal("缺确认目录")
	}
}
