// 处置人从本人工作台取得原执行版本和当前可用动作。
package server_test

import (
	"slices"
	"testing"
)

// TestPERExecutionDesk 执行待核不能出现重派、恢复或提前终止按钮。
func TestPERExecutionDesk(t *testing.T) {
	a, f, _ := executionActors(t)
	out := executionReady(t, a)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	list := f.call(t, approvalPath+"desk", object{"tab": "blocked"}, 200)
	if list["blocked"] != "1" || sizeOf(list["items"]) != 1 {
		t.Fatal("未显示获权的执行待核")
	}
	item := list["items"].([]any)[0].(object)
	if item["executionVersion"] != "2" || item["execution"] != "CHECKING" || !slices.Equal(item["actions"].([]any), []any{"CHECK"}) {
		t.Fatal("原号待核动作不符")
	}
	// 已审批资格不能用作处置资格。
	old := a.checker.call(t, approvalPath+"desk", object{"tab": "handled"}, 200)
	for _, entry := range old["items"].([]any) {
		if sizeOf(entry.(object)["actions"]) != 0 {
			t.Fatal("审批人多出执行动作")
		}
	}
}
