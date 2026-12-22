package directory

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
)

// workKey 按 Holo 稳定组织号识别同一业务，不依赖目录别名。
func workKey(action string, id uint32) string { return fmt.Sprintf("%s-%d", action, id) }

// limitLegacy 正式流程启用后，同范围的外部审批单不再出现在原确认入口。
// 规则到期不能导致恢复一条绕行路径；其他事项继续使用原流程。
func (h *orgHistory) limitLegacy(ctx context.Context) error {
	if len(h.approvals) == 0 {
		return nil
	}
	keys, err := h.Tx.HcmFlowRule.Query().Where(hcmflowrule.TenantID(int64(h.Actor.TenantID)), hcmflowrule.BookID(h.Actor.BookID),
		hcmflowrule.FormKey("org"), hcmflowrule.ValidFromLTE(h.Now)).Select(hcmflowrule.FieldRuleKey).Strings(ctx)
	if err != nil {
		return err
	}
	return h.removeLegacy(keys)
}

// removeLegacy 移除已切换到正式流程的候选申请。
func (h *orgHistory) removeLegacy(keys []string) error {
	used := map[string]bool{}
	for _, key := range keys {
		used[key] = true
	}
	visible := h.approvals[:0]
	for _, a := range h.approvals {
		id := a.OrgId
		if a.Action == "CREATE" {
			id = a.ParentId
		}
		if used[workKey(a.Action, id)] {
			delete(h.permits, a.ApprovalId)
			continue
		}
		visible = append(visible, a)
	}
	h.approvals = visible
	return nil
}
