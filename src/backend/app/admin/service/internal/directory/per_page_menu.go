// 人事和组织待办的页面菜单依据已核准的当前动作，只作入口提示。
package directory

import (
	"context"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// orgDeskActions 单独持有就能在流程里看到或发起组织变更的动作。提交、撤回、退回和下载要配合它们才有单据。
var orgDeskActions = []string{"create", "update", "move", "merge", "disable", "approve", "review", "recover", "exception_return", "audit"}

// PageMenus 与名册及个人授权共享同一选账快照和显式拒绝。rules 是调用方已按当前目录权限核过的审批规则配置资格。
func (s SelfAccess) PageMenus(ctx context.Context, rules bool) (*map[string]bool, error) {
	return readPersonnel(ctx, s, func(_ context.Context, r personnelRead) (*map[string]bool, error) {
		menus := r.pageMenus()
		menus["OrgDesk"] = r.orgDesk(rules)
		return &menus, nil
	})
}

// pageMenus 逐条核对本人当前授权，目录里登记了事项不等于已经授予。
func (r personnelRead) pageMenus() map[string]bool {
	items := personnelItems(r.cat)
	menus := map[string]bool{"Roster": len(r.entryScopes()) > 0}
	// 审批与办理相互独立，不按角色名补发。
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		if !ok || row.Kind != "STORE" || !r.q.At.Before(row.Until) || r.proof.Denied(r.cat, it.ID, row.ObjectID) {
			continue
		}
		markPersonnelMenu(menus, it.Action)
	}
	return menus
}

// orgDesk 组织待办的入口资格。没有登记组织事项的账套没有组织变更，能配规则也不给入口。
func (r personnelRead) orgDesk(rules bool) bool {
	items := map[string]scopecatalog.Item{}
	for _, it := range r.cat.Items {
		if it.Resource == "organization" {
			items[it.ID] = it
		}
	}
	// 管理员的规则配置不需要个人授权。
	if rules && len(items) > 0 {
		return true
	}
	return slices.ContainsFunc(r.proof.Rows, func(row scopeproof.Row) bool {
		it, ok := items[row.ItemID]
		// 流程接口不认带工资组限制的组织授权，这里同样不认。
		return ok && row.Group == "" && slices.Contains(orgDeskActions, it.Action) &&
			r.q.At.Before(row.Until) && !r.proof.Denied(r.cat, it.ID, row.ObjectID)
	})
}

// markPersonnelMenu 区分门店办理、执行确认及工作台参与资格。
func markPersonnelMenu(m map[string]bool, a string) {
	switch a {
	case "entry", "execute", "arrival", "takeover", "verify", "recover", "terminate":
		m["Entry"] = true
	case "regularize", "promote", "transfer", "secondment", "pay_change", "relation_change", "term_execute", "transfer_execute", "secondment_execute":
		m["Move"] = true
	case "exit", "confirm_exit", "exit_execute", "reschedule_exit", "cancel_exit", "restore_exit", "exit_replace":
		m["Exit"] = true
	case "approve", "receive", "review", "card_check", "enroll_check", "exception_return", "return":
		m["Desk"] = true
	}
	// 异动和离职的审批动作带有业务前缀。
	if strings.HasSuffix(a, "_approve") || strings.HasSuffix(a, "_receive") || strings.HasSuffix(a, "_return") || m["Entry"] || m["Move"] || m["Exit"] {
		m["Desk"] = true
	}
}
