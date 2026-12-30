// 改期子单的批准、退回与撤回只在原单锁内推进日期阶段，不另开草稿或第二轮事务。
package directory

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
)

// advanceDateDocket 改期子单按其审批结果推进办理稿，结束后不自动开新稿。
func (t *approvalTicket) advanceDateDocket() error {
	row := t.owners.docket
	// 子单阶段只反映自身审批结果，原单日期阶段另行推进。
	if err := t.moveDocket(row, t.Value.State); err != nil {
		return err
	}
	switch t.Value.State {
	case "RETURNED":
		return t.moveDateRoot("DATE_RETURNED")
	case "WITHDRAWN":
		return t.moveDateRoot("DATE_WITHDRAWN")
	}
	return nil
}

// expireDateVisit 实际改期退回或撤回只作废该次签署，保留报到和全部查验事实。
func (t *approvalTicket) expireDateVisit(c *ent.HcmCommand) error {
	v := t.body.DateVisit
	if !t.dateChild() || (t.Value.State != "RETURNED" && t.Value.State != "WITHDRAWN") {
		return nil
	}
	root, err := t.dateRoot()
	if err != nil {
		return err
	}
	if v == nil {
		return t.checkReportedPlan(root, c)
	}
	a := dateAttempt{report: v.Fact, visit: v.Inspection, change: t.row.ID}
	return t.checkDateLock(root, t.body.Data.GetArrivalDate(), a, c)
}

// moveDateRoot 原单日期阶段按当前值条件推进，旧页或并行改期一律冲突。
func (t *approvalTicket) moveDateRoot(to string) error {
	d := t.owners.docket
	root, err := t.Tx.HcmPerDocket.Query().Where(hcmperdocket.TenantID(d.TenantID), hcmperdocket.BookID(d.BookID),
		hcmperdocket.CaseID(d.RootCaseID)).Only(t.ctx)
	if err != nil {
		return ErrConflict
	}
	if root.Stage == to {
		return nil
	}
	scope := data.RescheduleScope{Tenant: d.TenantID, Book: d.BookID, Case: d.RootCaseID}
	_, err = data.SetDateStage(t.ctx, t.Tx, scope, data.DateStageChange{From: root.Stage, To: to})
	// 状态冲突对调用方只表示需重读，不泄露其他改期。
	if errors.Is(err, flow.ErrConflict) || errors.Is(err, flow.ErrInvalid) {
		return ErrConflict
	}
	return err
}

// applyDateApproved 改期终审后在同一事务内切原执行指令代，失败按业务受阻登记。
func (t *approvalTicket) applyDateApproved() error {
	if !t.dateChild() || t.Value.State != "APPROVED" {
		return nil
	}
	root, err := t.dateRoot()
	if err != nil {
		return err
	}
	// 已批未落实单独成阶段，再由落实结果推进到已落实或受阻。
	if err := t.markDatePending(root); err != nil {
		return err
	}
	if t.row.BusinessDate == nil || t.execution == nil {
		return ErrConflict
	}
	return t.switchApprovedDate(root)
}

// switchApprovedDate 只在成功切代后变更预留和接续入职。
func (t *approvalTicket) switchApprovedDate(root *data.RescheduleRoot) error {
	q := t.dateApply(root)
	res, err := data.ApplyDateSwitch(t.ctx, t.Tx, q)
	if err != nil {
		return dateConflict(err)
	}
	if res.Stage == data.DateApproved {
		if err = t.afterDateSwitch(root); err != nil {
			return err
		}
	}
	return t.finishDateExecution(res)
}

// afterDateSwitch 新代已写成，统一重切预占并登记实际入职后续。
func (t *approvalTicket) afterDateSwitch(root *data.RescheduleRoot) error {
	if t.body.DateVisit != nil {
		t.auto = &dateContinuation{visit: *t.body.DateVisit, root: root.Doc.CaseID, revision: t.row.ID, amend: t.execution.ID}
	}
	span := data.DateSpan{Original: root.Instr.EffectiveDay.Format(time.DateOnly), Next: t.row.BusinessDate.Format(time.DateOnly)}
	if _, ok := span.Released(); !ok {
		return nil
	}
	_, seat, err := t.dateParent()
	if err != nil || seat.Reserve == nil {
		return ErrConflict
	}
	// 免预占的原单没有可提前退还的预留。
	if !*seat.Reserve {
		return nil
	}
	d := root.Doc
	doc := data.SeatDocument{TenantID: d.TenantID, BookID: d.BookID, CaseID: d.CaseID, RevisionID: d.RevisionID}
	return seatError(doc.DelaySeats(t.ctx, t.Tx, data.DateSeatCut{Segment: seat.Segment, Day: *t.row.BusinessDate, Revision: t.row.ID, Proof: t.Value.Frozen.Digest, At: t.Now}))
}

// dateRoot 原单、已批修订、原执行和未封指令只从锁内装载。
func (t *approvalTicket) dateRoot() (*data.RescheduleRoot, error) {
	d := t.owners.docket
	scope := data.RescheduleScope{Tenant: d.TenantID, Book: d.BookID, Case: d.RootCaseID}
	root, err := data.LoadReschedule(t.ctx, t.Tx, scope)
	if err != nil {
		return nil, dateConflict(err)
	}
	return root, nil
}

// markDatePending 把原单从审批在途推进到待落实，允许重复回读同一阶段。
func (t *approvalTicket) markDatePending(root *data.RescheduleRoot) error {
	if root.Doc.Stage == data.DatePending {
		return nil
	}
	scope := data.RescheduleScope{Tenant: root.Doc.TenantID, Book: root.Doc.BookID, Case: root.Doc.CaseID}
	_, err := data.SetDateStage(t.ctx, t.Tx, scope, data.DateStageChange{From: root.Doc.Stage, To: data.DatePending})
	return dateConflict(err)
}

// dateApply 只由已批准改期构造切代依据，新日期取冻结业务日。
func (t *approvalTicket) dateApply(root *data.RescheduleRoot) data.DateApply {
	d := t.owners.docket
	return data.DateApply{Scope: data.RescheduleScope{Tenant: d.TenantID, Book: d.BookID, Case: d.RootCaseID}, From: data.DatePending,
		Switch: data.InstructionSwitch{Tenant: int64(t.row.TenantID), Book: t.row.BookID, Execution: root.Exec.ID,
			Amend: t.execution.ID, Day: *t.row.BusinessDate, Basis: t.Value.Frozen.Digest, At: t.Now}}
}

// finishDateExecution 已落实写成功回执，受阻只登记状态供调阅和续办。
func (t *approvalTicket) finishDateExecution(res data.DateApplyResult) error {
	row := t.execution
	if row == nil {
		return ErrConflict
	}
	// 成功回执与结果引用必须同时存在，旧代已经由切换封止。
	if res.Stage == data.DateApproved && res.Instruction != nil {
		out := dateExecResult{Receipt: fmt.Sprintf("date:%d", row.ID),
			Result: fmt.Sprintf("instruction:%d:%d", res.Instruction.ID, res.Instruction.Generation)}
		return t.saveDateExecution(row, "APPLIED", out)
	}
	// 业务受阻只落状态，不伪造回执或新指令代。
	if res.Stage == data.DateBlocked {
		return t.saveDateExecution(row, "BLOCKED", dateExecResult{Issue: "PER_DATE_BLOCKED"})
	}
	return ErrConflict
}

// dateExecResult 子单执行收口需要写入的回执、结果引用或受阻原因。
type dateExecResult struct {
	Receipt string // 成功回执号
	Result  string // 新指令代引用
	Issue   string // 受阻原因码
}

// saveDateExecution 按原版本条件更新子单执行，失败整笔回滚。
func (t *approvalTicket) saveDateExecution(row *ent.HcmExecution, state string, out dateExecResult) error {
	u := t.Tx.HcmExecution.UpdateOne(row).Where(e.Version(row.Version), e.State("READY")).
		SetState(state).SetUpdatedAt(t.Now).AddVersion(1)
	if state == "APPLIED" {
		u.SetReceiptKey(out.Receipt).SetResultRef(out.Result).SetFinishedAt(t.Now)
	}
	if out.Issue != "" {
		u.SetIssueCode(out.Issue)
	}
	saved, err := u.Save(t.ctx)
	if err != nil {
		return dateConflict(err)
	}
	t.execution = saved
	// 同步结清子单办理稿，避免已生效改期参与下一笔在办冲突。
	d := t.owners.docket
	return t.Tx.HcmPerDocket.UpdateOneID(d.ID).Where(hcmperdocket.RevisionID(t.row.ID), hcmperdocket.Stage("APPROVED")).SetStage(state).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
}

// dateConflict 只归一业务与版本冲突，设施错误必须原样交给外层回滚。
func dateConflict(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, flow.ErrConflict) || errors.Is(err, flow.ErrInvalid) || errors.Is(err, flow.ErrState) {
		return ErrConflict
	}
	return err
}

// recheckDateParent 在审期间若另有报到、异议、改期或处置，旧计划不能获批。
func (t *approvalTicket) recheckDateParent() error {
	root, err := t.dateRoot()
	if err != nil {
		return err
	}
	d := t.owners.docket
	if root.Doc.Stage != data.DateApproving || root.Child == nil || root.Child.ID != d.ID ||
		d.BasisDigest != orgDigest(root.Rev.ID, t.body.Data.GetArrivalDate(), root.Doc.Version, root.Instr.ID) {
		return ErrConflict
	}
	// 子单只改日期，同名核对仍按锁内原入职单和当前候选全集复核。
	if err := t.recheckDateNames(root); err != nil {
		return err
	}
	if err = t.reviewDateNumber(root); err != nil {
		return err
	}
	return t.reviewDateFacts(root)
}

// reviewDateFacts 终审重读当前报到和消息，旧版本取得的预览不能替代本次核实。
func (t *approvalTicket) reviewDateFacts(root *data.RescheduleRoot) error {
	w := &RescheduleWork{Root: root}
	if err := t.rescheduleArrivalFacts(w); err != nil {
		return err
	}
	if w.Issue || !t.matchesVisit(w) {
		return ErrConflict
	}
	if v := t.body.DateVisit; v != nil && !t.visitValid(v.Signer, true) {
		return ErrConflict
	}
	return t.recheckDateLocks(root)
}

// recheckDateLocks 不能凭送审时的锁期判断终审时是否仍能办理。
func (t *approvalTicket) recheckDateLocks(root *data.RescheduleRoot) error {
	locks, err := t.dateLocks(root, t.body.Data.GetArrivalDate())
	if err != nil {
		return dateConflict(err)
	}
	if len(locks) > 0 {
		return ErrConflict
	}
	return t.reviewDateDelta(root)
}

// matchesVisit 计划必须尚无报到，按实改期须引用最新的有效亲验。
func (t *approvalTicket) matchesVisit(w *RescheduleWork) bool {
	v := t.body.DateVisit
	if v == nil {
		return w.Fact == nil
	}
	return w.Fact != nil && w.Inspection != nil && w.Fact.ID == v.Fact && w.Inspection.ID == v.Inspection
}

// reviewDateDelta 终审按当前核准额度和本次额外预留再算，不补占或改变原工号。
func (t *approvalTicket) reviewDateDelta(root *data.RescheduleRoot) error {
	span := data.DateSpan{Original: root.Instr.EffectiveDay.Format(time.DateOnly), Next: t.body.Data.GetArrivalDate()}
	if _, added := span.Additions(); !added {
		return nil
	}
	_, seat, err := t.dateParent()
	if err != nil || seat.Reserve == nil {
		return ErrConflict
	}
	seat.Arrival = span.Original
	t.seat = seat
	// 与提交按同一差额期间、段号和单位来源复核。
	order, err := t.seatOrder()
	if err != nil {
		return err
	}
	return t.reviewExtraSeats(order, *seat.Reserve)
}

// recheckDateNames 改期不接受子单复制的查重依据，也不在改期事务中重派原单任务。
func (t *approvalTicket) recheckDateNames(root *data.RescheduleRoot) error {
	parent, err := t.oneDateApproval(root.Doc.CaseID)
	if err != nil || parent.owners == nil || parent.owners.docket.ID != root.Doc.ID || parent.row.ID != root.Doc.RevisionID {
		return ErrConflict
	}
	if err = parent.namesReady(); err != nil {
		return err
	}
	if parent.nameRefresh != nil || parent.nameRetry {
		return ErrConflict
	}
	return nil
}

// DateShortage 仅携带本次新增区间内核准的缺额日期，不带岗位或他人的占用。
type DateShortage []string

// Error 日期由后端按业务自然日升序产生。
func (days DateShortage) Error() string { return "入职编制不足：" + strings.Join(days, "、") }

// Unwrap 内部仍按原冲突回滚。
func (days DateShortage) Unwrap() error { return ErrConflict }

// reviewExtraSeats 只在当前校验失败后补算按日提示，不能用试算结果代替正式核验。
func (t *approvalTicket) reviewExtraSeats(order data.SeatOrder, held bool) error {
	err := seatError(order.ReviewSeats(t.ctx, t.Tx, held))
	if !errors.Is(err, ErrConflict) {
		return err
	}
	days, ok, check := order.Availability(t.ctx, t.Tx)
	if check == nil && ok && len(days) > 0 {
		return DateShortage(days)
	}
	return err
}
