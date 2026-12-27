// 更正和离职资格不可互相替代。
package per

import "testing"

// TestPER0053Catalog 申请与审批为两个可独立撤销的项目。
func TestPER0053Catalog(t *testing.T) {
	s, a := personnelCatalog("restore_exit")
	p, b := personnelCatalog("restore_exit_approve")
	if !a || !b || s.flow != "submit" || p.flow != "approve" || s.fields["term"] != "write" || p.fields["term"] != "read" {
		t.Fatal("更正目录不完整")
	}
}
