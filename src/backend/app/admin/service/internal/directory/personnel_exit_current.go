// 登记离职终审的唯一有效截止及按工作去重的待办投递。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// registerApprovedExit 只接有办理登记的正式原单，旧协议不追建安排。
func (t *approvalTicket) registerApprovedExit(cmd *ent.HcmCommand) error {
	if t.owners == nil || t.row.FormKey != "exit" || t.Value.State != "APPROVED" {
		return nil
	}
	doc := t.owners.docket
	if doc.Kind == "EXIT_REPLACE" {
		return t.applyReplacement(cmd)
	}
	if doc.Kind != "EXIT" || t.execution == nil || t.row.SubmitterBindingID == nil || *t.row.SubmitterBindingID != t.execution.InitiatorBindingID {
		return ErrConflict
	}
	// 原批准与待确认指令同事务确定，冲突时连审批一起回滚。
	if err := t.bindExitJob(doc); err != nil {
		return err
	}
	if err := t.recordHandler(cmd); err != nil {
		return err
	}
	return t.checkFirstCut(cmd, doc)
}

// checkFirstCut 核验无其他安排、在办及未明结果。
func (t *approvalTicket) checkFirstCut(cmd *ent.HcmCommand, doc *ent.HcmPerDocket) error {
	current, busy, err := perstore.LoadExitInterlock(t.ctx, t.Tx, doc, 0)
	if err != nil {
		return err
	}
	if current != nil || busy != (per.ExitInterlock{}) {
		return ErrConflict
	}
	return t.firstExitCut(cmd, doc)
}

// bindExitJob 仅从冻结的雇佣号确认工作，兼容已送但尚未登记工作主键的原单。
func (t *approvalTicket) bindExitJob(doc *ent.HcmPerDocket) error {
	p := t.body.Term
	if p == nil || p.Axis != "EXIT" || doc.PersonID == nil || p.Company != doc.CompanyKey {
		return ErrConflict
	}
	id, err := t.Tx.HcmPerEmployment.Query().Where(j.TenantID(doc.TenantID), j.EmploymentNo(p.Job), j.EmployerKey(p.Company), j.PersonID(*doc.PersonID), j.ExitRefIsNil()).ForUpdate().OnlyID(t.ctx)
	if ent.IsNotFound(err) || err == nil && doc.EmploymentID != nil && *doc.EmploymentID != id {
		return ErrConflict
	}
	if err != nil || doc.EmploymentID != nil {
		return err
	}
	// 既有登记缺工作号时只准按原版本补一次，随后统一推进办理版本。
	if err = t.Tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.RevisionID(doc.RevisionID), d.EmploymentIDIsNil()).SetEmploymentID(id).Exec(t.ctx); err != nil {
		return err
	}
	doc.EmploymentID = &id
	return nil
}

// firstExitCut 取属地最后工作日的次日零点，绝不写入尚未发生的实际收权时刻。
func (t *approvalTicket) firstExitCut(cmd *ent.HcmCommand, doc *ent.HcmPerDocket) error {
	p := t.body.Term
	schedule := per.ExitSchedule{Tenant: t.Actor.TenantID, Employment: p.Job, State: "PENDING", LastDay: p.Last, Zone: t.team.Book.TimeZone}
	status, err := schedule.At(t.Now)
	if err != nil || p.Day != status.Until || !status.Cutoff.Equal(t.execution.DueAt) {
		return ErrConflict
	}
	last, err := time.Parse(time.DateOnly, p.Last)
	if err != nil {
		return ErrConflict
	}
	// 以工作、安排修订和截止代区分停权任务。
	key := fmt.Sprintf("EXIT-%d-%d-1", *doc.EmploymentID, doc.RevisionID)
	cut, err := t.Tx.HcmPerExitCurrent.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetEmploymentID(*doc.EmploymentID).
		SetRevisionID(doc.RevisionID).SetApprovalID(doc.RevisionID).SetSubmitBindingID(*t.row.SubmitterBindingID).
		SetLastDay(last).SetState("PENDING").SetCutoffEpoch(1).SetCutKey(key).Save(t.ctx)
	if err != nil {
		return err
	}
	return t.enqueueExitCut(cmd, cut, status.Cutoff)
}

// enqueueExitCut 停权意图与交接、编制分开，不凭批准产生下游回执。
func (t *approvalTicket) enqueueExitCut(cmd *ent.HcmCommand, cut *ent.HcmPerExitCurrent, due time.Time) error {
	digest := exitIntentDigest(cut, due)
	task, err := t.Tx.HcmPerDelivery.Create().SetTenantID(cut.TenantID).SetBookID(cut.BookID).SetCommandID(cmd.ID).
		SetRevisionID(cut.RevisionID).SetInstructionKey(*cut.CutKey).SetKind("EXIT_CUT").SetTargetRef(fmt.Sprint(cut.EmploymentID)).
		SetPayloadDigest(digest).SetState("PENDING").SetNextAt(due).Save(t.ctx)
	if err != nil {
		return err
	}
	// 逾期才生效的截止不等下一轮定时，在本事务内立即由同一处理器停权。
	if t.Now.Before(due) {
		return nil
	}
	_, err = (exitCutRun{ctx: t.ctx, tx: t.Tx, now: t.Now}).apply(task.ID)
	return err
}
