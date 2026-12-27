// 已登记异动由经办人确认时，仍须单独验证执行许可。
package server_test

import "testing"

// TestPER0016HandlerDispatch 经办人可持专项执行权确认，办理权本身不代替执行权。
func TestPER0016HandlerDispatch(t *testing.T) {
	a := move0017(t)
	a.reader.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 403)
	perDirect(t, a.fixture, a.userID, "term_execute")
	if got := approvalConfirm(t, a.reader, entryAction(a.ready, "DISPATCH")); got["execution"] != "APPLIED" {
		t.Fatal("经办人未能按原批准执行转正")
	}
	a.statusAt(t, 0, "REGULAR")
}
