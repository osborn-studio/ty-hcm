// 亲验只随真实资格和原绑定生效，失效后保留旧事实，另行签署。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	attempt "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	instruction "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/flow"
	"time"
)

// visitValid 同日到岗只核派发权，实际改期还须具备本人提请权。
func (t *approvalTicket) visitValid(a flow.Actor, change bool) bool {
	m := t.team.Members[a.MemberID]
	return m != nil && workActor(m) == a && t.arrivalPermitFor(m) && (!change || t.datePermitFor(m))
}

// replaceLostVisit 只在锁内核实原亲验失效后放行另一人重新查验。
func (v *ArrivalWork) replaceLostVisit(report *ent.HcmPerArrival, cmd *ent.HcmCommand) error {
	t, d := v.ticket, v.docket
	old, err := t.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID), fact.Kind("INSPECT"), fact.PriorID(report.ID)).Order(ent.Desc(fact.FieldID)).First(t.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	signer := flow.Actor{MemberID: uint32(old.MemberID), BindingID: old.BindingID, PersonKey: old.ActorKey}
	ins, err := t.Tx.HcmPerInstruction.Query().Where(instruction.TenantID(d.TenantID), instruction.BookID(d.BookID),
		instruction.ExecutionID(v.exec.execution.ID), instruction.SealedAtIsNil()).Only(t.ctx)
	if err != nil {
		return err
	}
	change := report.ActualDay.Format(time.DateOnly) != ins.EffectiveDay.Format(time.DateOnly)
	if t.visitValid(signer, change) {
		return nil
	}
	return v.invalidateVisit(old, cmd)
}

// invalidateVisit 既有尝试由原状态机判定，不能覆盖已经确认或作废的亲验。
func (v *ArrivalWork) invalidateVisit(old *ent.HcmPerArrival, cmd *ent.HcmCommand) error {
	t, d := v.ticket, v.docket
	used, err := t.Tx.HcmPerArrivalCheck.Query().Where(attempt.TenantID(d.TenantID), attempt.BookID(d.BookID),
		attempt.RevisionID(d.RevisionID), attempt.InspectionID(old.ID)).Exist(t.ctx)
	if err != nil || used {
		return err
	}
	return t.Tx.HcmPerArrivalCheck.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetCaseID(d.CaseID).
		SetTryKey(orgDigest(d.RevisionID, old.ID, cmd.ID)).SetArrivalID(*old.PriorID).SetInspectionID(old.ID).SetEntryExecID(v.exec.execution.ID).
		SetEdition(1).SetState("INVALID").SetBlocks([]byte("[]")).SetCommandID(cmd.ID).SetCreatedAt(t.Now).Exec(t.ctx)
}
