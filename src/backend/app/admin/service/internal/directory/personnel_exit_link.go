// 原离职不动，关联单独立冻结、派发和受理，使用原工作与相同的企业锁。
package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// exitDates 旧截止和拟截止以外的期间不参与改期判定。
func (v *exitReview) exitDates() error {
	d := v.owners.docket
	r := &perstore.ExecutionRecord{Row: v.execution, Docket: d, Actor: workActor(v.me), At: v.Now}
	if v.cut.State == "PENDING" {
		if err := r.ReadInstruction(v.ctx, v.Tx); err != nil {
			return err
		}
		if err := v.locked.ChangeClosure(v.ctx, v.Tx, r, &v.closing); err != nil {
			return err
		}
	}
	v.registered = r
	return v.readDates()
}

// readDates 批量核对生效段和全部相关锁期。
func (v *exitReview) readDates() error {
	r, d := v.registered, v.owners.docket
	// 使用真实的双人核准和生效时间取期间锁。
	w := &perstore.ExecutionPeriods{Business: "EXIT", Companies: []string{d.CompanyKey}, Aliases: v.aliases}
	if err := r.Periods(v.ctx, v.Tx, w); err != nil {
		return err
	}
	var err error
	v.job, v.dates, err = v.locked.ChangeDates(v.ctx, v.Tx, w)
	if err == nil && (v.job.EmploymentNo != v.body.Term.Job || len(v.dates.Effective) == 0) {
		return ErrConflict
	}
	return err
}

// checkChange 在原提交日复原可受理条件，再以实际办理日查跨日与锁期。
func (v *exitReview) checkChange(actor flow.Actor) error {
	l := v.link
	q := per.ExitChangeRequest{Source: l.Source, Action: l.Action, NewDay: l.Last, Reason: l.Reason, BindingID: actor.BindingID, Authorized: v.authorizedExit(actor, l.Action),
		OriginalState: v.current.State, Unapplied: true, AttemptsClosed: true, Dates: v.dates}
	if q.Action == "RESCHEDULE_EXIT" {
		q.Action = "RESCHEDULE"
	}
	change, err := q.Submit(v.arrangement(), l.Submitted, per.ExitInterlock{})
	if err != nil {
		return ErrConflict
	}
	// 重核办理日，原截止已过必须有真实收权事实。
	p := per.ExitProgress{Current: v.arrangement(), At: v.Now, Approval: "APPROVED", Execution: "READY"}
	plan, err := change.Progress(p)
	if err != nil || plan.OriginalPassed && v.cut.CutAt == nil {
		return ErrConflict
	}
	return v.recheckExit(change, p, plan, actor)
}

// recheckExit 办理跨日必须仍有旧停权凭据，当日恢复才重新核卡。
func (v *exitReview) recheckExit(change per.ExitChange, p per.ExitProgress, plan per.ExitChangeDecision, actor flow.Actor) error {
	v.applicant = actor
	if plan.OriginalPassed {
		if err := v.checkCutReceipt(); err != nil {
			return err
		}
	}
	if plan.NeedsRecovery {
		if err := v.recoverExit(actor); err != nil {
			return err
		}
	}
	// 每次都使用实际办理时的资料和主体。
	check := per.ExitRecheck{BindingID: actor.BindingID, Authorized: true, Dates: v.dates, RecoveryVerified: v.recovery != nil}
	if !change.CanApply(p, check) {
		return ErrConflict
	}
	return nil
}

// exitDraft 预览阶段只生成内存中的新修订和审批池，不写入数据库。
func (v *exitReview) exitDraft() (*approvalTicket, error) {
	d := *v.owners.docket
	a := workActor(v.me)
	d.OwnerMember, d.OwnerBindingID, d.OwnerEpoch = int64(a.MemberID), a.BindingID, 1
	d.Kind, d.Stage, d.ParentRevisionID = v.link.Action, "SUBMIT", &v.row.ID
	o := &caseOwners{docket: &d, people: v.owners.people, assigned: map[int64]flow.Actor{a.BindingID: a}}
	p := v.body.entryPayload
	// 替代已生效后本次只继承有效离职内容，不复用上一次申请。
	p.Replacement = nil
	p.ExitLink, p.Owner, p.Key = &v.link, a.PersonKey, orgDigest(v.link, v.current.Identity)
	// 新关联键和提交日与原工作分别冻结，避免修改原始申请内容。
	p.Digest = orgDigest(p.Key, p.Term)
	status, err := v.arrangement().At(v.Now)
	if err != nil {
		return nil, err
	}
	day := v.Now.In(status.Cutoff.Location()).Format(time.DateOnly)
	p.Data = &api.PersonnelDraftData{EmployerKey: &d.CompanyKey, ArrivalDate: &day}
	n := &approvalTicket{ticket: &ticket{workSession: v.workSession, record: v.record, row: &ent.HcmRevision{FormKey: "exit", ID: d.RevisionID, Version: 1}},
		aliases: v.aliases, rulesPER: v.rulesPER, owners: o, body: approvalPayload{entryPayload: p, SourceSystem: "PER_EXIT"}}
	n.Value = flow.Revision{Number: 1, Version: 1, State: "DRAFT", Owner: a}
	return n, n.exitCandidates()
}

// exitCandidates 独立重选生效规则，历史经办、员工本人和本次提交者均回避。
func (t *approvalTicket) exitCandidates() error {
	if err := t.selectRule(); err != nil {
		return err
	}
	if len(t.fixed.rule.Nodes) != 1 {
		return ErrConflict
	}
	d := t.owners.docket
	t.pool = &personnelTaskPool{docket: d, stored: map[int64][]*ent.HcmPerTaskPool{}}
	if err := t.poolHistory([]*ent.HcmPerDocket{d}, map[int64]*approvalTicket{d.CaseID: t}); err != nil {
		return err
	}
	// 冻结申请与批准的独立身份。
	if err := t.preparePool(); err != nil {
		return err
	}
	if len(t.pool.routes) != 1 || len(t.pool.routes[0]) == 0 {
		return ErrConflict
	}
	return nil
}

// submitExitLink 以本次操作本人而非旧经办冻结新修订。
func (t *approvalTicket) submitExitLink(v *exitReview, req flow.Request, reason string) (*api.PersonnelApprovalReceipt, error) {
	if err := t.createExitCase(v.record.ID); err != nil {
		return nil, err
	}
	cmd, err := t.workSession.record(req, fmt.Sprint(t.record.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	secret, err := perstore.RecordReason(t.ctx, t.Tx, cmd, reason)
	if err != nil {
		return nil, err
	}
	// 说明只留密封引用，送审与任务、证据一并提交。
	if err = t.registerLink(v, secret); err != nil {
		return nil, err
	}
	if err = t.sendExitLink(cmd); err != nil {
		return nil, err
	}
	return t.finishLinkCheck(v, cmd)
}

// finishLinkCheck 先冻结经办核查再结束受理。
func (t *approvalTicket) finishLinkCheck(v *exitReview, cmd *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	if err := t.appendExitCheck(v, cmd); err != nil {
		return nil, err
	}
	_, err := t.log(cmd, caseRef(v.record.ID), workLog{Revision: 1, After: t.Value.Version, ReasonDigest: v.link.Reason, Receipt: t.row.ID})
	return t.receipt(), err
}

// createExitCase 受理身份独立，原确认和原离职均只作来源。
func (t *approvalTicket) createExitCase(original int64) error {
	p := t.body.entryPayload
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	d := t.owners.docket
	t.record, err = t.Tx.HcmCase.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetBusinessCode("PER").SetObjectKey(rand.Text()).
		SetCompanyKey(d.CompanyKey).SetCorrectionOfID(original).Save(t.ctx)
	if err != nil {
		return err
	}
	// 关联修订使用自己的申请人绑定。
	t.row, err = t.Tx.HcmRevision.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(t.record.ID).
		SetRevisionNo(1).SetOwnerMemberID(d.OwnerMember).SetOwnerBindingID(d.OwnerBindingID).SetFormKey("exit").
		SetFormVersion("1").SetSubjectKey(p.Store).SetPayload(raw).SetApprovalState("DRAFT").Save(t.ctx)
	return err
}

// registerLink 办理登记继承本人和工作，保留本次说明与原截止代。
func (t *approvalTicket) registerLink(v *exitReview, secret int64) error {
	return t.registerExit(v, map[string]any{"reasonRef": secret, "link": v.link})
}

// registerExit 关联单和另立的待确认单均使用独立的登记。
func (t *approvalTicket) registerExit(v *exitReview, form any) error {
	d := t.owners.docket
	raw, err := json.Marshal(form)
	if err != nil {
		return err
	}
	// 同根登记保留全链路回避历史。
	row, err := t.Tx.HcmPerDocket.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(t.record.ID).
		SetRootCaseID(d.RootCaseID).SetRevisionID(t.row.ID).SetParentRevisionID(v.row.ID).SetKind(d.Kind).
		SetSubjectKey(d.SubjectKey).SetPersonID(v.job.PersonID).SetEmploymentID(v.job.ID).SetCompanyKey(d.CompanyKey).SetOrgID(d.OrgID).
		SetOwnerMember(d.OwnerMember).SetOwnerBindingID(d.OwnerBindingID).SetStage("SUBMIT").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields(d.AllowedFields).SetBasisDigest(v.proof).SetForm(raw).Save(t.ctx)
	if err != nil {
		return err
	}
	// 切换到新登记，原登记继续有效。
	t.owners.docket, t.pool.docket = row, row
	return nil
}

// sendExitLink 以实际送审日冻结每日可立即办理的独立指令。
func (t *approvalTicket) sendExitLink(cmd *ent.HcmCommand) error {
	loc, err := time.LoadLocation(t.team.Book.TimeZone)
	if err != nil {
		return err
	}
	t.day, err = time.Parse(time.DateOnly, *t.body.Data.ArrivalDate)
	if err != nil {
		return err
	}
	due, err := time.ParseInLocation(time.DateOnly, t.day.Format(time.DateOnly), loc)
	if err != nil {
		return err
	}
	return t.issueExitLink(cmd, due)
}

// issueExitLink 提交期依据来自本次锁后的原安排和新日期。
func (t *approvalTicket) issueExitLink(cmd *ent.HcmCommand, due time.Time) error {
	b := flow.Basis{RuleID: t.fixed.row.ID, Steps: 1, EffectiveAt: due, Digest: orgDigest(t.row.ID, t.body.entryPayload, t.fixed.rule)}
	move, err := t.poolMove(flow.Decision{Action: "SUBMIT", Actor: t.Value.Owner, Authorized: true, Number: 1, ExpectedVersion: 1, Current: b, Preview: b, Complete: true})
	if err != nil {
		return err
	}
	if err = t.persistMove(move, &api.PersonnelApprovalAction{Action: "SUBMIT"}); err != nil {
		return err
	}
	// 经办人与送审参与各自留痕。
	if err = t.recordHandler(cmd); err != nil {
		return err
	}
	if err = t.participate(cmd.ID, "SUBMITTER", nil); err != nil {
		return err
	}
	return t.moveDocket(t.owners.docket, t.Value.State)
}
