// 人事动作目录由权限判定表统一导出，部署目录核对和正式入口共用这份名单。
package per

import (
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/flow"
)

// PersonnelActionNames 返回代码当前接受的全部人事权限动作，按稳定次序唯一列出。
func PersonnelActionNames() []string {
	names := map[string]bool{}
	add := func(actions ...string) {
		for _, action := range actions {
			// 空值不进入权限目录。
			if action != "" {
				names[action] = true
			}
		}
	}
	// 字段动作与固定目录动作直接取自现有判定表，不另造清单。
	for action := range fieldSteps {
		add(action)
	}
	for action := range catalogSpecs {
		add(action)
	}
	// 审批、执行及编排动作在固定表单上共用或分别授予。
	add("approve", "return", "withdraw", "recover", "exception_return", "cancel", "cancel_confirm", "terminate",
		"execute", "takeover", "receive", "submit", "review", "audit", "history_approve",
		"regularize", "promote", "pay_change", "resolve", "exit", "transfer", "secondment")
	for _, form := range flow.PersonnelForms() {
		// 入职和历史沿用无前缀动作，历史终审单独区分。
		if form == "entry" || form == "history" {
			continue
		}
		add(form)
		for _, verb := range []string{"approve", "return", "withdraw", "recover", "exception_return",
			"cancel", "cancel_confirm", "terminate", "execute", "takeover", "checkName", "proxyFill"} {
			add(form + "_" + verb)
		}
		// 只有跨店调动和支援存在接收店确认步骤。
		if form == "transfer" || form == "secondment" {
			add(form + "_receive")
		}
	}
	return slices.Sorted(maps.Keys(names))
}
