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
	// 字段动作与固定目录动作直接取自现有判定表，不另造清单。
	addFieldActionNames(names)
	addCatalogActionNames(names)
	addBaseActionNames(names)
	addOutwardActionNames(names)
	addFormActionNames(names)
	return slices.Sorted(maps.Keys(names))
}

// addFieldActionNames 将字段矩阵动作纳入目录。
func addFieldActionNames(names map[string]bool) {
	for action := range fieldSteps {
		names[action] = true
	}
}

// addCatalogActionNames 将服务端固定条件动作纳入目录。
func addCatalogActionNames(names map[string]bool) {
	for action := range catalogSpecs {
		names[action] = true
	}
}

// addBaseActionNames 加入审批、执行和编号提交共用的无前缀动作。
func addBaseActionNames(names map[string]bool) {
	for _, action := range []string{"approve", "return", "withdraw", "recover", "exception_return", "cancel",
		"cancel_confirm", "terminate", "execute", "takeover", "receive", "submit", "review", "audit",
		"history_approve", "regularize", "promote", "pay_change", "pay_approve", "relation_change", "resolve", "exit", "transfer", "secondment"} {
		names[action] = true
	}
}

// addOutwardActionNames 加入资料办理授权时使用的对外名，只供核对目录，不进入判定表。
// 内部名仍保留在名单里，否则按旧名单配好的目录会多出事项。
func addOutwardActionNames(names map[string]bool) {
	for _, action := range []string{"phone_edit", "identity_edit", "card_edit", "card_check"} {
		names[action] = true
	}
}

// addFormActionNames 按固定表单和动作生成需独立授予的表单动作。
func addFormActionNames(names map[string]bool) {
	for _, form := range flow.PersonnelForms() {
		// 入职和历史沿用无前缀动作，历史终审已单独列出。
		if form == "entry" || form == "history" {
			continue
		}
		addSingleFormActions(names, form)
	}
}

// addSingleFormActions 加入一个表单的全部固定审批和执行动作。
func addSingleFormActions(names map[string]bool, form string) {
	names[form] = true
	for _, verb := range []string{"approve", "return", "withdraw", "recover", "exception_return",
		"cancel", "cancel_confirm", "terminate", "execute", "takeover", "checkName", "proxyFill"} {
		names[form+"_"+verb] = true
	}
	// 只有跨店调动和支援存在接收店确认步骤。
	if form == "transfer" || form == "secondment" {
		names[form+"_receive"] = true
	}
}
