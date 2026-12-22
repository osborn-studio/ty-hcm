// 结构变动复核来源、预约、待办及在途指令。原指令只能排除自身。
package directory

import (
	"context"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"slices"
)

// structuralChecks 在预览、受理与真实发布共用同一目标和有效日。
func (h *orgHistory) structuralChecks(ctx context.Context, a *api.OrgApproval, own int64) bool {
	if !structural(a.Action) {
		return true
	}
	view, err := orgperiod.At(h.rows, h.root, a.EffectiveOn)
	n := view[a.OrgId]
	if err != nil || !h.source.completeFacts() || n.Status != "ON" || n.ID == h.root || !validDestination(a, n, view) {
		return false
	}
	impacted := h.impactedNodes(a, view)
	if len(impacted) == 0 || !h.unassigned(ctx, impacted, a.EffectiveOn) {
		return false
	}
	if a.Action != "MOVE" && !h.closable(ctx, a) {
		return false
	}
	if a.MergeId != 0 {
		impacted[a.MergeId] = true
	}
	return h.noPending(ctx, impacted, own)
}

// closable 停用和合并按生效时刻检查岗位、成员和外部引用。
func (h *orgHistory) closable(ctx context.Context, a *api.OrgApproval) bool {
	at, err := orgclock.Start(a.EffectiveOn, h.zone)
	if err != nil || h.source.inUse(map[uint32]string{a.OrgId: a.EffectiveOn}) {
		return false
	}
	for _, r := range h.source.Facts.Rules {
		if r.OrgID == a.OrgId && r.TenantID == h.Actor.TenantID && (r.Period.Until == "" || r.Period.Until > a.EffectiveOn) {
			return false
		}
	}
	return orgactivation.CanDisable(ctx, h.Tx.Client(), orgactivation.Query{TenantID: h.Actor.TenantID, At: at}, a.OrgId) == nil
}

// noPending 按企业批量检查待审及已批但结果未知的事项，不查询其他企业的内容。
func (h *orgHistory) noPending(ctx context.Context, ids map[uint32]bool, own int64) bool {
	tenant := int64(h.Actor.TenantID)
	rows, err := h.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(tenant), hcmrevision.FormKey("org"), hcmrevision.IDNEQ(own),
		hcmrevision.ApprovalStateIn("PENDING", "BLOCKED", "APPROVED")).Select(hcmrevision.FieldID, hcmrevision.FieldApprovalState, hcmrevision.FieldPayload).All(ctx)
	if err != nil {
		return false
	}
	closed, ok := pendingIDs(rows, ids)
	if !ok {
		return false
	}
	if len(closed) == 0 {
		return true
	}
	count, err := h.Tx.HcmExecution.Query().Where(hcmexecution.TenantID(tenant), hcmexecution.RevisionIDIn(closed...), hcmexecution.StateIn("APPLIED", "TERMINATED")).Count(ctx)
	return err == nil && count == len(closed)
}

// impactedNodes 预约冲突不能在两个日期之间插入结构版本。
func (h *orgHistory) impactedNodes(a *api.OrgApproval, view map[uint32]orgperiod.Node) map[uint32]bool {
	n := view[a.OrgId]
	impacted := map[uint32]bool{n.ID: true}
	for id := range view {
		path, _ := orgperiod.Path(view, id)
		if slices.Contains(path, n.ID) {
			impacted[id] = true
		}
	}
	for _, r := range h.rows {
		if r.From > h.today && (impacted[r.ID] || impacted[r.ParentID] || r.ID == a.MergeId || r.ID == a.ParentId) {
			return nil
		}
	}
	return impacted
}

// pendingIDs 不返回审批正文，只取需要核对最终执行回执的修订。
func pendingIDs(rows []*ent.HcmRevision, ids map[uint32]bool) ([]int64, bool) {
	var closed []int64
	for _, r := range rows {
		var d workData
		if json.Unmarshal(r.Payload, &d) != nil || d.Form.GetOrganization() == nil {
			return nil, false
		}
		a := d.Form.Organization
		if !ids[d.Scope] && !ids[a.MergeId] && !ids[a.ParentId] {
			continue
		}
		if r.ApprovalState != "APPROVED" {
			return nil, false
		}
		closed = append(closed, r.ID)
	}
	return closed, true
}
