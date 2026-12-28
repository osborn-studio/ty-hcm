// 只在已持有业务锁的事务中核对改期和取消，不回写用途或重新开放历史资料。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// currentExits 在用安排优先。仅在没有现行安排时才取最后一次取消用于核对旧截止。
func currentExits(rows []*ent.HcmPerExitCurrent) map[int64]*ent.HcmPerExitCurrent {
	var active []*ent.HcmPerExitCurrent
	cancelled := make(map[int64]*ent.HcmPerExitCurrent)
	for _, v := range rows {
		if v.ClosedAt == nil {
			active = append(active, v)
			continue
		}
		prior := cancelled[v.EmploymentID]
		if prior == nil || v.ClosedAt.After(*prior.ClosedAt) {
			cancelled[v.EmploymentID] = v
		}
	}
	// 重复的现行安排仍按冲突拒绝，不回退到旧取消。
	out := retentionIndex(active, func(v *ent.HcmPerExitCurrent) int64 { return v.EmploymentID })
	for id, v := range cancelled {
		if _, ok := out[id]; !ok {
			out[id] = v
		}
	}
	return out
}

// changedExits 批量核实 0052 已采用的关联单，处理中或仅送审的申请不影响资料期限。
func (f *retentionBatch) changedExits(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	for _, cut := range f.exits {
		if cut != nil && cut.ApprovalID != cut.RevisionID {
			ids = append(ids, cut.ApprovalID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// 仅取归属与生效信息，禁止加载申请正文和原因。
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(f.tenant), d.RevisionIDIn(ids...), d.KindIn("RESCHEDULE_EXIT", "CANCEL_EXIT"), d.Stage("APPLIED")).
		Select(d.FieldRevisionID, d.FieldBookID, d.FieldCaseID, d.FieldKind, d.FieldSubjectKey, d.FieldCompanyKey, d.FieldParentRevisionID, d.FieldEmploymentID).All(ctx)
	if err != nil {
		return err
	}
	f.amendments = retentionIndex(rows, func(v *ent.HcmPerDocket) int64 { return v.RevisionID })
	return nil
}

// revisedWindow 原窗口必须在关联单生效时仍然有效，精确到边界相等也不延长。
func (f *retentionBatch) revisedWindow(v *ent.HcmPerRetention, cut *ent.HcmPerExitCurrent) {
	if cut == nil || v.State != "OPEN" || v.ClosedAt != nil || v.UseUntil == nil && v.DueAt == nil {
		return
	}
	doc := f.amendments[cut.ApprovalID]
	if !changeMatches(v, cut, doc) {
		return
	}
	when := f.effectiveChange(cut, doc)
	if when == nil || when.After(f.at) || when.Before(v.FromAt) {
		return
	}
	// 已经失效的任一限制都不能借另一份尚未到期的限制重新开放。
	if v.UseUntil != nil && !when.Before(*v.UseUntil) || v.DueAt != nil && !when.Before(*v.DueAt) {
		return
	}
	// 仅移除当前批的旧离职窗口，随后按有效安排和雇佣重新计算。
	v.DueAt, v.UseUntil = nil, nil
}

// changeMatches 必须是本工作、同主体和同一原批准修订的关联单。
func changeMatches(v *ent.HcmPerRetention, cut *ent.HcmPerExitCurrent, doc *ent.HcmPerDocket) bool {
	if doc == nil || doc.BookID != v.BookID || cut.BookID != v.BookID || doc.SubjectKey != *v.SubjectKey || doc.CompanyKey != *v.CompanyKey {
		return false
	}
	if doc.EmploymentID == nil || *doc.EmploymentID != cut.EmploymentID || doc.ParentRevisionID == nil || *doc.ParentRevisionID != cut.RevisionID {
		return false
	}
	return doc.Kind == "CANCEL_EXIT" && cut.State == "CANCELLED" && cut.ClosedAt != nil ||
		doc.Kind == "RESCHEDULE_EXIT" && cut.CutoffEpoch > 1 && cut.ClosedAt == nil
}

// effectiveChange 执行实际结束时刻不会被后续确认、投递或停权回写覆盖。
func (f *retentionBatch) effectiveChange(cut *ent.HcmPerExitCurrent, doc *ent.HcmPerDocket) *time.Time {
	approval, exec := f.revisions[cut.ApprovalID], f.executions[cut.ApprovalID]
	if !approvedExit(f.revisions[cut.RevisionID], approval, cut.BookID) || approval.CaseID != doc.CaseID {
		return nil
	}
	if exec == nil || exec.BookID != cut.BookID || exec.State != "APPLIED" || exec.HandlerCode != "PER_TERM" {
		return nil
	}
	return exec.FinishedAt
}
