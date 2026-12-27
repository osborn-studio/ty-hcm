// 上一轮审批结束依据和已确认到岗的事实由当前原单回查。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/flow"
)

// ReadRelease 退回或撤回后的接手必须同时核实终态、释放凭证及旧待办。
func (s *Takeover) ReadRelease(ctx context.Context, tx *ent.Tx) error {
	r := s.Revision
	// 已确认的原单保留查验、审批和执行身份，后续只能另派补查。
	if r.ApprovalState == "APPROVED" {
		var err error
		s.Confirmed, err = tx.HcmPerArrivalCheck.Query().Where(a.TenantID(r.TenantID), a.BookID(r.BookID), a.CaseID(r.CaseID), a.RevisionID(r.ID), a.StateIn("CONFIRMED", "APPLIED")).Exist(ctx)
		return err
	}
	if r.PreviousID == nil || r.ApprovalState != "DRAFT" {
		return nil
	}
	return s.previousReleased(ctx, tx)
}

// previousReleased 上一稿必须和审批任务、释放的来源同时对应。
func (s *Takeover) previousReleased(ctx context.Context, tx *ent.Tx) error {
	r := s.Revision
	for _, old := range s.Parties.Revisions {
		if old.ID != *r.PreviousID {
			continue
		}
		// 只认同单上一修订，必须已结束且来源已释放。
		if old.CaseID != r.CaseID || old.RevisionNo+1 != r.RevisionNo || !s.ended(old) {
			return flow.ErrConflict
		}
		ok, err := tx.HcmPerClaim.Query().Where(c.TenantID(r.TenantID), c.BookID(r.BookID), c.RevisionID(old.ID), c.State("RELEASED"), c.ClosedAtNotNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return flow.ErrConflict
		}
		s.Released = true
		return nil
	}
	return flow.ErrConflict
}

// ended 只看该次的最终代，退回原因必须能同原人处理的任务互证。
func (s *Takeover) ended(old *ent.HcmRevision) bool {
	if old.DecidedAt == nil || old.SubmitterBindingID == nil {
		return false
	}
	for _, v := range s.Parties.Executions {
		if v.RevisionID == old.ID {
			return false
		}
	}
	return s.taskEnded(old)
}

// taskEnded 核实最后一代实际办理记录。
func (s *Takeover) taskEnded(old *ent.HcmRevision) bool {
	for n := len(s.Parties.Tasks) - 1; n >= 0; n-- {
		v := s.Parties.Tasks[n]
		if v.RevisionID != old.ID {
			continue
		}
		if v.HandledAt == nil || v.HandledBy == nil {
			return false
		}
		if old.ApprovalState == "WITHDRAWN" {
			return v.State == "CLOSED" && s.Docket.Stage != "RETURNED"
		}
		return old.ApprovalState == "RETURNED" && v.State == "RETURNED" && v.Reason != nil && old.DecisionReason != nil && *v.Reason == *old.DecisionReason
	}
	return false
}
