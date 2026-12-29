// 人事页面菜单依据已核准的当前门店动作，只作入口提示。
package directory

import (
	"context"
	"strings"
)

// PageMenus 与名册及个人授权共享同一选账快照和显式拒绝。
func (s SelfAccess) PageMenus(ctx context.Context) (*map[string]bool, error) {
	return readPersonnel(ctx, s, func(_ context.Context, r personnelRead) (*map[string]bool, error) {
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
		return &menus, nil
	})
}

// markPersonnelMenu 区分门店办理、执行确认及工作台参与资格。
func markPersonnelMenu(m map[string]bool, a string) {
	switch a {
	case "entry", "execute", "arrival", "takeover", "verify", "recover", "terminate":
		m["Entry"] = true
	case "regularize", "promote", "transfer", "secondment", "pay_change", "relation_change", "term_execute", "transfer_execute", "secondment_execute", "pay_execute":
		m["Move"] = true
	case "exit", "confirm_exit", "exit_execute", "reschedule_exit", "cancel_exit", "restore_exit", "exit_replace":
		m["Exit"] = true
	case "approve", "receive", "review", "checkCard", "enroll_check", "exception_return", "return", "old_staff_check":
		m["Desk"] = true
	}
	// 异动和离职的审批动作带有业务前缀。
	if strings.HasSuffix(a, "_approve") || strings.HasSuffix(a, "_receive") || strings.HasSuffix(a, "_return") || m["Entry"] || m["Move"] || m["Exit"] {
		m["Desk"] = true
	}
}
