// 改期预览在同一企业锁内装配原批准、执行、核验、锁期和编制。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	attempt "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// PreviewReschedule 只读预览不写命令，service 回调只运行既有判定层。
func (w Workflow) PreviewReschedule(ctx context.Context, in *api.ReschedulePreviewRequest, decide func(*RescheduleWork, string) *api.ReschedulePreviewReply) (*api.ReschedulePreviewReply, error) {
	id, err := rescheduleTarget(in.GetCaseId(), in.GetRevisionId(), in.GetDay(), in.GetRequestId())
	if err != nil || decide == nil {
		return nil, ErrInvalid
	}
	var out *api.ReschedulePreviewReply
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		work, err := x.rescheduleWork(id, in.GetRevisionId(), in.GetDay())
		if err != nil {
			return err
		}
		if err = work.proposeTrial(in.ProbationEnd, in.GetDay()); err != nil {
			return err
		}
		out = decide(work, in.GetDay())
		// 只投影本次提出人获准的试用期与复核所需原件。
		work.previewTerms(out, in.Day)
		return nil
	})
	return out, err
}

// rescheduleTarget 编号、业务日和点击请求号均按原文校验。
func rescheduleTarget(caseID, revisionID, day, request string) (int64, error) {
	id, err := ParseRecordID(caseID)
	rev, revErr := ParseRecordID(revisionID)
	_, dayErr := per.BusinessPeriod(day, day)
	if err != nil || revErr != nil || rev <= 0 || dayErr != nil || !validKey(request) {
		return 0, ErrInvalid
	}
	return id, nil
}

// rescheduleWork 读取器和判定回调始终在同一锁内，不在事务外保存临时状态。
func (x *workSession) rescheduleWork(id int64, revision, day string) (*RescheduleWork, error) {
	rows, err := x.approvalTickets(id)
	if err != nil || len(rows) != 1 || fmt.Sprint(rows[0].row.ID) != revision {
		return nil, ErrConflict
	}
	t := rows[0]
	// 原执行和关联子单也必须在同一批锁内读取。
	root, err := data.LoadReschedule(x.ctx, x.Tx, data.RescheduleScope{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, Case: id})
	if err != nil {
		return nil, err
	}
	// 现经办比对原经办代次，到岗人使用自己的账号代次。
	epoch := x.Actor.Epoch
	if t.currentOwner() {
		epoch = root.Doc.OwnerEpoch
	}
	work := &RescheduleWork{Root: root, Actor: workActor(t.me), Epoch: epoch, Authority: t.docketProof(root.Doc).Scope,
		Role: "HR", Zone: t.team.Book.TimeZone, Now: t.Now, Aliases: t.aliases}
	if err = x.fillReschedule(t, work, day); err != nil {
		return nil, err
	}
	return work, nil
}

// fillReschedule 逐项补齐核验、资格、原试用安排和报到事实。
func (x *workSession) fillReschedule(t *approvalTicket, w *RescheduleWork, day string) error {
	if err := x.fillRescheduleState(t, w, day); err != nil {
		return err
	}
	w.source = t
	w.Handle = t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT")
	w.Arrival = t.rescheduleArrivalPermit()
	w.Original = w.Arrival && (&entryExecution{approvalTicket: t}).arrivalPermit()
	return x.rescheduleDependencies(t, w, day)
}

// fillRescheduleState 取锁内核验现况、原试用安排和当前新日的有效期重核。
func (x *workSession) fillRescheduleState(t *approvalTicket, w *RescheduleWork, day string) error {
	state, terms, err := x.rescheduleBase(t, w)
	if err != nil {
		return err
	}
	// 批准后的新会话按原冻结容量选择恢复试算依据。
	t.seat = t.issuedSeat(terms.Capacity == "EXEMPT")
	employment := terms.Arrangement.Relation
	if employment == "FULL_TIME" {
		employment = "FULL"
	}
	w.State, w.Employment, w.ProbationEnd, w.NoProbation = state, employment, terms.Arrangement.TrialUntil, terms.NoTrial
	// 提交与预览共用服务端查找，不接收页面传来的证据引用。
	recheck, err := data.FindDateExpiry(x.ctx, x.Tx, data.DateExpiryLookup{Doc: w.Root.Doc, Revision: w.Root.Rev.ID, Day: day})
	if err != nil {
		return err
	}
	w.Recheck = recheck
	return t.currentTrial(w)
}

// rescheduleBase 统一读取锁内核验现况和原批准条款。
func (x *workSession) rescheduleBase(t *approvalTicket, w *RescheduleWork) (VerifyState, per.IssueTerms, error) {
	v := &VerifyWork{t: t, Doc: w.Root.Doc, Now: t.Now, Zone: w.Zone, Actor: w.Actor, Aliases: t.aliases}
	// b36e 统一提供阶段、资料版、逐项结论和同名结论。
	state, err := v.ReadVerifyState(x.ctx)
	if err != nil {
		return VerifyState{}, per.IssueTerms{}, err
	}
	terms, err := t.issuedTerms(w.Root.Doc)
	if err != nil {
		return VerifyState{}, per.IssueTerms{}, err
	}
	return state, terms, nil
}

// rescheduleArrivalPermit 到岗确认人使用 arrival 动作和 submit 流程，不借用入职提交权。
func (t *approvalTicket) rescheduleArrivalPermit() bool {
	return t.datePermitFor(t.me)
}

// datePermitFor 对指定亲验人的当前门店和提请权限复核，不能借用审批人的授权。
func (t *approvalTicket) datePermitFor(m *scopeproof.Colleague) bool {
	if m == nil || t.owners == nil {
		return false
	}
	q := t.approvalRequest(m, "arrival", "arrival", "ARRIVAL")
	q.Actor, q.Maker = t.partyRoot(m.Person), t.partyRoot(t.owners.docket.SubjectKey)
	q.Flow = "submit"
	return t.storePermit(m, q, t.body.Store)
}

// rescheduleDependencies 锁期与新增编制在同批锁内读取，没有新增日则不查空位。
func (x *workSession) rescheduleDependencies(t *approvalTicket, w *RescheduleWork, day string) error {
	original := w.Root.Instr.EffectiveDay.Format(time.DateOnly)
	var err error
	w.Locks, err = t.dateLocks(w.Root, day)
	if err != nil {
		return err
	}
	w.Vacancy, err = x.rescheduleVacancy(t, w.Root, original, day)
	if err != nil {
		return err
	}
	if err = t.dateNumber(w, day); err != nil {
		return err
	}
	return x.rescheduleArrivalFacts(w)
}

// dateAffected41 与 ArrivalDates.affected 保持同一含末日的锁期查询区间。
func dateAffected41(original, next string) (orgfacts.Period, error) {
	period, err := per.BusinessPeriod(min(original, next), max(original, next))
	if next < original {
		period.Until = original
	}
	return period, err
}

// rescheduleVacancy 新增日借用原岗位，但以独立改期段试算，不把原单整段重复占位。
func (x *workSession) rescheduleVacancy(t *approvalTicket, root *data.RescheduleRoot, original, day string) (func(orgfacts.Period) ([]string, bool), error) {
	extra, ok := (data.DateSpan{Original: original, Next: day}).Additions()
	if !ok {
		return nil, nil
	}
	order, err := t.seatOrder()
	if err != nil {
		return nil, err
	}
	order = dateSeatOrder(order, extra, 0)
	// 判定层给出的区间必须与锁内拟占区间完全一致。
	return func(p orgfacts.Period) ([]string, bool) {
		if p != extra {
			return nil, false
		}
		missing, complete, err := order.Availability(x.ctx, x.Tx)
		return missing, complete && err == nil
	}, nil
}

// dateSeatOrder 预留分属子修订，但段号、占用和份额始终归原入职。
func dateSeatOrder(order data.SeatOrder, extra orgfacts.Period, revision int64) data.SeatOrder {
	order.Document.RevisionID = revision
	order.Original = perstore.SeatProof{}
	order.Jobs = append([]data.SeatJob(nil), order.Jobs...)
	order.Jobs[0].Occupancy = order.Jobs[0].Need.Job
	order.Jobs[0].Need.Period = extra
	order.Jobs[0].Need.Scope = orgfacts.Period{}
	return order
}

// rescheduleArrivalFacts 一次读取报到与亲验，最近实到不被旧消息覆盖。
func (x *workSession) rescheduleArrivalFacts(w *RescheduleWork) error {
	d := w.Root.Doc
	rows, err := x.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID)).Order(ent.Asc(fact.FieldFactNo), ent.Asc(fact.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	w.Issue = perstore.ArrivalPending(rows)
	for _, row := range rows {
		// 实到与亲验分别保留最新一条，消息不覆盖实到。
		if row.Kind == "REPORT" {
			w.Fact = row
		}
		if row.Kind == "INSPECT" {
			w.Inspection = row
		}
	}
	return x.excludeExpiredVisit(w)
}

// excludeExpiredVisit 退回和撤回保留来过的事实，原签署不能再用。
func (x *workSession) excludeExpiredVisit(w *RescheduleWork) error {
	if w.Inspection == nil {
		return nil
	}
	d := w.Root.Doc
	invalid, err := x.Tx.HcmPerArrivalCheck.Query().Where(attempt.TenantID(d.TenantID), attempt.BookID(d.BookID), attempt.CaseID(d.CaseID),
		attempt.RevisionID(d.RevisionID), attempt.InspectionID(w.Inspection.ID), attempt.State("INVALID")).Exist(x.ctx)
	if invalid {
		w.Inspection = nil
	}
	return err
}

// dateLocks 提交和审批使用与原入职执行相同的锁定业务。
func (t *approvalTicket) dateLocks(root *data.RescheduleRoot, day string) ([]*ent.HcmPerPeriodLock, error) {
	period, err := dateAffected41(root.Instr.EffectiveDay.Format(time.DateOnly), day)
	if err != nil {
		return nil, err
	}
	return data.ReadDateLocks(t.ctx, t.Tx, root.Doc, data.DateLockQuery{Business: "ENTRY", Period: period, Aliases: t.aliases, At: t.Now})
}
