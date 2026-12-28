// 复用原单及审批事务，送审和批准时重读当前工作范围与现场异议。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// checkSubmission 仅在已核准的原件及用工安排上检查资料计划，不再重复查重或预占。
func (t *approvalTicket) checkSubmission(d *ent.HcmPerDocket) error {
	// 已批执行的资料重核由原执行入口处理。
	if d.Stage != "VERIFY" && d.Stage != "RETURNED" && d.Stage != "PENDING" {
		return nil
	}
	plan, err := t.submissionPlan(d)
	if err != nil {
		return err
	}
	issue, err := t.entryIssue(d)
	if err != nil {
		return err
	}
	// 只接受原安排核准后安装的三项实际版本。
	v := t.body.Issued
	ready := perstore.EntrySubmission{Plan: plan, Stage: d.Stage, Mode: d.FillMode, Arrangements: v != nil && v.Post > 0 && v.Duty > 0 && v.Payroll > 0, ArrivalIssue: issue}
	if !ready.Ready() {
		return ErrConflict
	}
	return nil
}

// submissionPlan 当前修订的本人、代录、在职共用及待核卡均使用同一资料装配器。
func (t *approvalTicket) submissionPlan(d *ent.HcmPerDocket) (perstore.EntryPlan, error) {
	root, err := data.EntryProfileRoot(t.ctx, t.Tx, d)
	if err != nil || root == 0 {
		return perstore.EntryProfile{Stage: d.Stage}.Reconcile(), err
	}
	op := data.EntryOperator{Actor: t.Actor, At: t.Now}
	check := data.EntryProfileCheck{Root: root, Revision: d.RevisionID, Operator: op}
	check.Materials = (data.EntryProfileMaterials{Store: t.capacityStore()}).Read
	return check.LockedPlan(t.ctx, t.Tx)
}

// entryIssue 一次取出本修订的异议事实和对应结论，不用同单其他修订的处理结果。
func (t *approvalTicket) entryIssue(d *ent.HcmPerDocket) (bool, error) {
	rows, err := t.Tx.HcmPerArrival.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.CaseID(d.CaseID), a.RevisionID(d.RevisionID),
		a.KindIn("MISMATCH", "OBJECTION", "VERIFY", "INVALID")).ForShare().All(t.ctx)
	return submissionIssue(rows), err
}

// submissionIssue 仅明确失效的异议可放行，核实属实的错误仍须按原批准纠错。
func submissionIssue(rows []*ent.HcmPerArrival) bool {
	cleared := map[[2]int64]bool{}
	for _, row := range rows {
		if row.Kind == "INVALID" && row.PriorID != nil {
			cleared[[2]int64{row.RevisionID, *row.PriorID}] = true
		}
	}
	for _, row := range rows {
		if (row.Kind == "MISMATCH" || row.Kind == "OBJECTION") && !cleared[[2]int64{row.RevisionID, row.ID}] {
			return true
		}
	}
	return false
}
