// 组织结构变更必须在企业锁内检查生效日以后仍会引用该分支的任职和已批准入职。
package directory

import (
	"context"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"strconv"
	"time"
)

// unassigned 成员账号和人事任职分属不同模型，不可用平台账号数量推断。
func (h *orgHistory) unassigned(ctx context.Context, ids map[uint32]bool, day string) bool {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil || len(ids) == 0 {
		return false
	}
	units := make([]int64, 0, len(ids))
	stores := make([]string, 0, len(ids))
	for id := range ids {
		units = append(units, int64(id))
		stores = append(stores, strconv.FormatUint(uint64(id), 10))
	}
	// 当前及未来任职都在范围内，恰好于该日结束的记录不再占用。
	used, err := h.Tx.HcmPerSegment.Query().Where(s.TenantID(int64(h.Actor.TenantID)), s.OrgIDIn(units...), s.ReplacedByIsNil(),
		s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(at))).Exist(ctx)
	return err == nil && !used && h.noEntryPromise(ctx, stores)
}

// noEntryPromise 已批准待生效的预约按实际门店键核对，含免预占政策。
func (h *orgHistory) noEntryPromise(ctx context.Context, stores []string) bool {
	tenant := int64(h.Actor.TenantID)
	ids, err := h.Tx.HcmRevision.Query().Where(r.TenantID(tenant), r.FormKey("entry"), r.ApprovalState("APPROVED"), r.SubjectKeyIn(stores...)).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err == nil
	}
	pending, err := h.Tx.HcmExecution.Query().Where(e.TenantID(tenant), e.RevisionIDIn(ids...), e.StateNotIn("APPLIED", "TERMINATED")).Exist(ctx)
	return err == nil && !pending
}
