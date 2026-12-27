// 离职确认的执行资格不包含原因码读取资格。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/per"
	"strings"
	"testing"
)

// TestPER0051Reason 三条返回路径按当前可读字段裁剪。
func TestPER0051Reason(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	a.actualCut51(t)
	q := entryAction(a.ready, "CONFIRM_EXIT")
	preview := a.officer.call(t, approvalPath+"preview", q, 200)
	done := approvalConfirm(t, a.officer, q)
	replay := a.officer.call(t, approvalPath+"change", q, 200)
	for _, r := range []object{preview, done, replay} {
		if strings.Contains(fmt.Sprint(r), "contract-end") {
			t.Error("未获原因权限仍返回离职原因")
		}
	}
}

// TestPER0051ReasonMatrix 公司明确开放时按同一动作授权可读，单店关闭后旧回执也必须隐藏。
func TestPER0051ReasonMatrix(t *testing.T) {
	a := confirmEnv51(t, reasonCatalog51)
	seedMatrix12(t, a.approvalEnv, "co1")
	a.actualCut51(t)
	q := entryAction(a.ready, "CONFIRM_EXIT")
	if approvalConfirm(t, a.officer, q)["termValue"] != "contract-end" {
		t.Fatal("公司和动作均明确许可仍未返回原因")
	}
	// 旧命令需要重新核对当下独立店版本。
	m := per.InitialFieldMatrix()
	m["handle"]["exitReason"] = "none"
	(matrixRecord12{4001, "INDEPENDENT", m}).save(t, a.approvalEnv)
	if strings.Contains(fmt.Sprint(a.officer.call(t, approvalPath+"change", q, 200)), "contract-end") {
		t.Fatal("单店收权后仍能回看")
	}
}

// reasonCatalog51 同一动作单独开通原因字段。
func reasonCatalog51(items []object) []object {
	items = exitCatalog51(items)
	for _, item := range items {
		if item["id"] == "per.confirm_exit" {
			item["profile"].(object)["fields"].(object)["exitReason"] = []string{"read"}
		}
	}
	return items
}
