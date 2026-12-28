// 人事动作目录由代码中的权限条件统一导出，供部署目录逐项核对。
package per

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
)

// TestPERConfigActionList 导出动作包含全部字段动作、服务端目录动作和表单动作，且排序去重。
func TestPERConfigActionList(t *testing.T) {
	names := PersonnelActionNames()
	index := actionIndex(t, names)
	// 现有判定表里的动作必须全部导出。
	assertTableActions(t, index)
	// 固定表单动作按表单独立授予。
	assertFormActions(t, index)
}

// actionIndex 检查清单非空、排序、无重复并返回索引。
func actionIndex(t *testing.T, names []string) map[string]bool {
	t.Helper()
	if len(names) == 0 {
		t.Fatal("未导出任何人事物动作")
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Fatal("动作清单未排序或存在重复")
	}
	index := map[string]bool{}
	for _, name := range names {
		// 空项直接拒绝。
		if name == "" || index[name] {
			t.Fatal("动作清单含空项或重复")
		}
		index[name] = true
	}
	return index
}

// assertTableActions 核对字段动作与固定目录动作均由现有表导出。
func assertTableActions(t *testing.T, index map[string]bool) {
	t.Helper()
	for action := range fieldSteps {
		if !index[action] {
			t.Fatalf("字段动作未进入目录清单：%s", action)
		}
	}
	for action := range catalogSpecs {
		if !index[action] {
			t.Fatalf("目录动作未进入清单：%s", action)
		}
	}
}

// assertFormActions 核对各固定表单的审批、退回、执行动作均被导出。
func assertFormActions(t *testing.T, index map[string]bool) {
	t.Helper()
	for _, form := range flow.PersonnelForms() {
		// 入职和历史沿用无前缀动作。
		if form == "entry" || form == "history" {
			continue
		}
		assertFormVerbs(t, index, form)
	}
	for _, action := range []string{"history_approve", "regularize", "promote", "pay_change", "resolve", "exit",
		"transfer", "secondment", "transfer_receive", "secondment_receive"} {
		if !index[action] {
			t.Fatalf("固定动作未进入清单：%s", action)
		}
	}
}

// assertFormVerbs 核对一个表单的全部固定动作。
func assertFormVerbs(t *testing.T, index map[string]bool, form string) {
	t.Helper()
	for _, verb := range []string{"approve", "return", "withdraw", "recover", "exception_return",
		"cancel", "cancel_confirm", "terminate", "execute", "takeover", "checkName", "proxyFill"} {
		if !index[form+"_"+verb] {
			t.Fatalf("%s 表单动作未进入清单：%s_%s", form, form, verb)
		}
	}
}
