// 实到受锁先保存查验和独立阻碍，恢复只回待查验，不替代改期批准。
package directory

import (
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// dateAttempt 同次亲验的原始指向、关联改期和实际受阻明细。
type dateAttempt struct {
	day                   string // 已核实的实际业务日
	report, visit, change int64  // 原报到、本次查验和已送审的改期修订
	blocks                []byte // 只留本次命中的锁及交集
}

// invalidate 查验失效即不可用于送审，原事实和关联申请始终可追溯。
func (a dateAttempt) invalidate(t *approvalTicket, root *data.RescheduleRoot, c *ent.HcmCommand) error {
	d := root.Doc
	if a.blocks == nil {
		a.blocks = []byte("[]")
	}
	q := t.Tx.HcmPerArrivalCheck.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetCaseID(d.CaseID).
		SetTryKey(orgDigest(d.RevisionID, a.visit, c.ID)).SetArrivalID(a.report).SetEntryExecID(root.Exec.ID).
		SetEdition(1).SetState("INVALID").SetBlocks(a.blocks).SetCommandID(c.ID).SetCreatedAt(t.Now)
	if a.visit != 0 {
		q.SetInspectionID(a.visit)
	}
	if a.change != 0 {
		q.SetChangeRevisionID(a.change)
	}
	return q.Exec(t.ctx)
}

// dateBlocks 每段只记与本次改写相交的业务日，止日为排他上界。
func dateBlocks(root *data.RescheduleRoot, day string, locks []*ent.HcmPerPeriodLock) ([]byte, error) {
	p, err := dateAffected41(root.Instr.EffectiveDay.Format(time.DateOnly), day)
	if err != nil {
		return nil, err
	}
	var blocks []map[string]any
	for _, l := range locks {
		until := p.Until
		if l.ValidUntil != nil {
			until = min(until, l.ValidUntil.Format(time.DateOnly))
		}
		blocks = append(blocks, map[string]any{"code": "PER_PERIOD_LOCK", "book": l.BookID, "company": l.CompanyKey, "business": l.BusinessCode,
			"from": max(p.From, l.ValidFrom.Format(time.DateOnly)), "until": until, "lock": l.ID, "version": l.Version, "effective": l.ActivatedAt, "proof": l.ProofKey})
	}
	return json.Marshal(blocks)
}

// inspectDateLock 实到与原日不一致才核改期锁，绝不按纯计划受阻。
func (v *ArrivalWork) inspectDateLock(row *ent.HcmPerArrival, cmd *ent.HcmCommand) error {
	root, err := v.ticket.dateRoot()
	if err != nil {
		return err
	}
	a := dateAttempt{report: *row.PriorID, visit: row.ID}
	return v.ticket.checkDateLock(root, row.ActualDay.Format(time.DateOnly), a, cmd)
}

// checkReportedPlan 在审计划允许先登记实到，尚未亲验不得虚构签署或绑定原计划。
func (t *approvalTicket) checkReportedPlan(root *data.RescheduleRoot, c *ent.HcmCommand) error {
	d := root.Doc
	row, err := t.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID), fact.Kind("REPORT")).Only(t.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return t.checkDateLock(root, row.ActualDay.Format(time.DateOnly), dateAttempt{report: row.ID}, c)
}

// checkDateLock 查验完成和退回撤回时立即重判，送审前新增的锁也走同一逻辑。
func (t *approvalTicket) checkDateLock(root *data.RescheduleRoot, day string, a dateAttempt, c *ent.HcmCommand) error {
	if root.Instr.EffectiveDay.Format(time.DateOnly) == day {
		return nil
	}
	locks, err := t.dateLocks(root, day)
	if err != nil {
		return err
	}
	if len(locks) == 0 && a.change == 0 && (a.visit == 0 || root.Exec.State != "BLOCKED") {
		return nil
	}
	a.day = day
	return t.persistDateLock(root, a, c, locks)
}

// persistDateLock 为本次查验记录交集，再按原执行现态决定是否需要首次登记受阻。
func (t *approvalTicket) persistDateLock(root *data.RescheduleRoot, a dateAttempt, c *ent.HcmCommand, locks []*ent.HcmPerPeriodLock) error {
	if len(locks) > 0 {
		var err error
		a.blocks, err = dateBlocks(root, a.day, locks)
		if err != nil {
			return err
		}
	}
	// 已在受阻中的补充查验也不能作为解锁后的新签名。
	if err := a.invalidate(t, root, c); err != nil {
		return err
	}
	if len(locks) == 0 || root.Exec.State == "BLOCKED" {
		return nil
	}
	return t.blockActualDate(root, a.report)
}

// blockActualDate 复用原单未投递核查、受阻证据与审计，不产生入职或改期执行。
func (t *approvalTicket) blockActualDate(root *data.RescheduleRoot, report int64) error {
	e, err := t.executionTicket(root.Doc.CaseID)
	if err != nil {
		return err
	}
	if err = e.loadRegistered("BLOCK"); err != nil {
		return err
	}
	if e.current.State != "READY" || e.current.AttemptNo != 0 || e.closing.Cause != "PER_PERIOD_LOCK" {
		return ErrConflict
	}
	// 与正式查验或退回命令分开留存原单受阻的审计。
	q := &api.PersonnelApprovalAction{Action: "BLOCK"}
	if err = e.signClosure(q); err != nil {
		return err
	}
	req := e.request("BLOCK", fmt.Sprintf("date-lock-%d-%d", report, e.current.Version), caseRef(root.Doc.CaseID), e.proof)
	req.ActorKey, req.ActionCode = e.personnelActor(e.me.BindingID), "PER_BLOCK"
	_, err = e.commitClosure(q, req)
	return err
}

// rejectLockedDate 只受理签署人本人被实际日期锁拒绝的尝试，不能冒用他人亲验。
func (x *workSession) rejectLockedDate(t *approvalTicket, w *RescheduleWork) error {
	p := w.Inspection
	if len(w.Locks) == 0 || p == nil || w.Fact == nil || p.PriorID == nil || *p.PriorID != w.Fact.ID ||
		p.BindingID != w.Actor.BindingID || p.MemberID != int64(w.Actor.MemberID) || p.ActorKey != w.Actor.PersonKey {
		return ErrConflict
	}
	req := t.request("ARRIVAL_LOCK", fmt.Sprintf("actual-lock-%d", p.ID), caseRef(p.CaseID), p.ID)
	req.ActorKey, req.ActionCode = t.personnelActor(w.Actor.BindingID), "PER_ARRIVAL_LOCK"
	c, err := x.record(req, t.revisionRef(), "COMPLETED")
	if err != nil {
		return err
	}
	// 命令只代表本次受阻结果，不占用改期请求号。
	a := dateAttempt{report: w.Fact.ID, visit: p.ID}
	if err = t.checkDateLock(w.Root, p.ActualDay.Format(time.DateOnly), a, c); err != nil {
		return err
	}
	_, err = t.log(c, req.ObjectKey, workLog{Revision: t.Value.Number, Receipt: "BLOCKED", Reason: "PER_PERIOD_LOCK"})
	return err
}

// restoreVisit 受锁期间未派发、且本次查验已作废时，恢复只要求能重新查验。
func (t *entryExecution) restoreVisit() (per.EntryGate, bool) {
	g, r := t.gate, t.registered
	if t.current.IssueCode != "PER_PERIOD_LOCK" || t.current.AttemptNo != 0 || t.body.Issued == nil ||
		t.closing.Cause != "PER_DEPENDENCY" || t.entryIssue() != "PER_ARRIVAL" || g.Permanent || !data.ArrivalWindow(r.Docket.Stage, "INSPECT") {
		return g, false
	}
	// 改期被锁时已登记失效。按期到岗查验后才锁定的，在本次恢复时作废原亲验。
	if (t.stop == nil || t.stop.Inspection == nil) && !t.visitInvalidated() {
		return g, false
	}
	g.Dependencies = true
	return g, true
}

// signRecheck 同日查验后才遇锁时没有改期失效记录，必须以原单报到和亲验事实签署恢复。
func (t *entryExecution) signRecheck() error {
	r, s := t.registered, t.stop
	if s == nil || t.current.IssueCode != "PER_PERIOD_LOCK" || t.current.AttemptNo != 0 || t.closing.Cause != "PER_DEPENDENCY" {
		return nil
	}
	// 既有改期失效凭据仍由原路径复核，不把未核消息或异议当作已到岗。
	if perstore.ArrivalPending(s.rows) {
		return ErrConflict
	}
	if t.visitInvalidated() {
		return nil
	}
	if err := s.ReadVisits(s.rows, r.Docket.RevisionID); err != nil {
		return err
	}
	if !r.RecheckPair(s.Report, s.Inspection) {
		return ErrConflict
	}
	t.proof = orgDigest(t.proof, s.Report, s.Inspection)
	return nil
}

// visitInvalidated 原锁定尝试只覆盖当时的亲验，后续重验遇锁须重新作废。
func (t *entryExecution) visitInvalidated() bool {
	if t.stop == nil {
		return false
	}
	old := t.registered.Confirmation
	if old == nil || old.State != "INVALID" {
		return false
	}
	// 事实已按办理次序读取，只有本修订最近一次亲验可以作为对照。
	var latest int64
	for _, row := range t.stop.rows {
		if row.RevisionID == t.row.ID && row.Kind == "INSPECT" {
			latest = row.ID
		}
	}
	return latest == valueOf(old.InspectionID)
}

// restoreCheck 写入失效凭据与解除受阻在同一事务，不能让旧亲验直接触发入职。
func (t *entryExecution) restoreCheck(cmd *ent.HcmCommand) error {
	if s := t.stop; s != nil && s.Inspection != nil {
		attempt := dateAttempt{report: s.Report.ID, visit: s.Inspection.ID}
		root := &data.RescheduleRoot{Doc: t.registered.Docket, Exec: t.execution}
		if err := attempt.invalidate(t.approvalTicket, root, cmd); err != nil {
			return err
		}
	}
	return t.registered.SetBlock(t.ctx, t.Tx, 0)
}

// supplementVisit 退回后受锁的经办人可补记事实，受阻不开放普通查验权或可提交签名。
func (v *ArrivalWork) supplementVisit() bool {
	e := v.exec
	return v.docket.Stage == "DATE_RETURNED" && v.docket.EmploymentID == nil && e.current.State == "BLOCKED" &&
		e.current.IssueCode == "PER_PERIOD_LOCK" && e.current.AttemptNo == 0 && e.entryHandler() && e.arrivalPermit() && e.rescheduleArrivalPermit()
}
