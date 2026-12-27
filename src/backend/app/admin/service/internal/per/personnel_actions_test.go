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
	if len(names) == 0 {
		t.Fatal("未导出任何人事物动作")
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Fatal("动作清单未排序或存在重复")
	}
	index := map[string]bool{}
	for _, name := range names {
		if name == "" || index[name] {
			t.Fatal("动作清单含空项或重复")
		}
		index[name] = true
	}
	// 字段动作和固定目录动作直接由现有判定表导出。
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
	// 各表单的固定审批、退回、接手和执行动作必须逐一覆盖。
	for _, form := range flow.PersonnelForms() {
		if form == "entry" || form == "history" {
			continue
		}
		for _, verb := range []string{"approve", "return", "withdraw", "recover", "exception_return", "cancel", "cancel_confirm", "terminate", "execute", "takeover", "checkName", "proxyFill"} {
			if !index[form+"_"+verb] {
				t.Fatalf("%s 表单动作未进入清单：%s_%s", form, form, verb)
			}
		}
	}
	for _, action := range []string{"history_approve", "regularize", "promote", "pay_change", "resolve", "exit", "transfer", "secondment", "transfer_receive", "secondment_receive"} {
		if !index[action] {
			t.Fatalf("固定动作未进入清单：%s", action)
		}
	}
}
