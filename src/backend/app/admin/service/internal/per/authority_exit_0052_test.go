// 离职关联动作需按目录独立验权。
package per

import "testing"

// TestPER0052Catalog 旧离职权限不能作为新动作的预检授权。
func TestPER0052Catalog(t *testing.T) {
	for _, action := range []string{"reschedule_exit", "cancel_exit"} {
		v, ok := personnelCatalog(action)
		if !ok || v.node != "submit" || v.flow != "submit" || v.state != "DRAFT" || v.fields["term"] != "write" {
			t.Fatal(action)
		}
	}
}
