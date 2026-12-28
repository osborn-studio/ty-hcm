// 已登记离职上的关联送审与原号回查。所有入口共用企业、雇佣和原单锁。
package directory

import (
	"context"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// exitLink 仅冻结业务引用，说明正文由命令密封。
type exitLink struct {
	Action    string              // 关联动作。
	Original  int64               // 本次所据原单。
	Source    per.ExitArrangement // 不可跨代的截止依据。
	Submitted time.Time           // 首次提交的属地判定时刻。
	Last      string              // 新末日。
	Revoke    bool                // 已确认撤销。
	Reason    string              // 原因摘要。
}

// exitReview 汇总同一次企业锁内的事实。
type exitReview struct {
	uses            []exitItemUse          // 仅按本次确认前查实的原交接办理。
	*entryExecution                        // 当前原离职。
	cut             *ent.HcmPerExitCurrent // 本代截止。
	locked          *perstore.LockedExit   // 同代批准与实际工作。
	job             *ent.HcmPerEmployment  // 具体雇佣。
	dates           per.ExitDateBasis      // 变动和期间锁。
	link            exitLink               // 本次送审依据。
	recovery        *perstore.ExitRecovery // 当日核查依据。
	cutReceipt      string                 // 按工作查实的停权回执。
	applicant       flow.Actor             // 本次关联申请人。
	checked         perstore.ExitCheck     // 经办签署时的独立核查。
	checkedID       int64                  // 防止补核后沿用原预览。
	beforeSeats     []*ent.HcmPerSeat      // 确认前的原始席位，不由已退还的空片反推。
	restore         *exitRestore           // 当前已确认离职的补回计划。
}

// exitAction 固定新动作域，不能接受未知前后缀。
func exitAction(action string) bool {
	return action == "RESCHEDULE_EXIT" || action == "CANCEL_EXIT" || action == "CONFIRM_EXIT" || action == "RESTORE_EXIT"
}

// exitAction 复用审批命令、预览和不明提交的主库查证机制。
func (w Workflow) exitAction(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if !actionProof(q, write) || !exitReason(q) || q.ExecutionVersion == "" || q.RevisionNo == "" || q.ExpectedVersion == "" || q.Generation < 0 {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		t, err := x.originalExit(id)
		if err != nil {
			return err
		}
		out, err = t.requestExit(q, write)
		return err
	})
	return out, err
}

// originalExit 只准正式登记和原批准身份进入离职处理。
func (x *workSession) originalExit(id int64) (*exitReview, error) {
	e, err := x.executionTicket(id)
	if err != nil {
		return nil, err
	}
	if e.owners == nil || e.owners.docket.Kind != "EXIT" || e.body.Term == nil || e.body.Term.Axis != "EXIT" || !e.matchesDocket(e.owners.docket) {
		return nil, ErrConflict
	}
	return &exitReview{entryExecution: e}, nil
}

// authorizedExit 复查提出人原绑定与当下动作权，独立排除员工本人。
func (t *approvalTicket) authorizedExit(a flow.Actor, action string) bool {
	m := t.team.Members[a.MemberID]
	return m != nil && workActor(m) == a && t.owners != nil && t.partyRoot(a.PersonKey) != t.partyRoot(t.owners.docket.SubjectKey) &&
		t.permit(m, strings.ToLower(action), "submit", "DRAFT")
}

// requestExit 区分本人旧命令和新办，分别按原代和现行截止验权后返回。
func (v *exitReview) requestExit(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	req, err := v.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	// 同键先查原受理。
	if write {
		old, err := v.prior(req)
		if err != nil {
			return nil, err
		}
		if old != nil {
			return v.exitReplay(old.ResultRef, q.Action)
		}
	}
	return v.beginExit(q, req, write)
}

// beginExit 页面必须同时持有批准和执行的当前版本。
func (v *exitReview) beginExit(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	var err error
	if q.RevisionNo != fmt.Sprint(v.Value.Number) || q.ExpectedVersion != fmt.Sprint(v.Value.Version) || q.Generation != v.Value.Generation || q.ExecutionVersion != fmt.Sprint(v.current.Version) {
		return nil, ErrConflict
	}
	if err = v.lockExit(0); err != nil {
		return nil, err
	}
	// 只有实际写入且已持有账号和企业排他锁时才补做到期停权；预览不产生任何写入。
	if write {
		if err = v.settleExitCut(); err != nil {
			return nil, err
		}
	}
	if !v.exitPermit(q.Action) {
		return nil, ErrForbidden
	}
	if q.Action == "CONFIRM_EXIT" {
		return v.confirmExit(q, req, write)
	}
	return v.propose(q, req, write)
}

// exitReplay 从受理命令反查关联原件，禁止借旧号查看他人申请。
func (v *exitReview) exitReplay(ref, action string) (*api.PersonnelApprovalReceipt, error) {
	if action == "CONFIRM_EXIT" {
		return v.replayConfirmation(ref)
	}
	id, err := per.RecordID(ref)
	if err != nil {
		return nil, ErrConflict
	}
	// 关联原单与审批人不可跨次借用回执。
	rows, err := v.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].body.ExitLink == nil || rows[0].body.ExitLink.Action != action || rows[0].body.ExitLink.Original != v.record.ID || rows[0].Value.Owner != workActor(v.me) {
		return nil, ErrConflict
	}
	if !v.replayExitPermit(rows[0].body.ExitLink) {
		return nil, ErrForbidden
	}
	return rows[0].receipt(), nil
}

// lockExit 新办不排除任何修订，批准只排除本张关联单。
func (v *exitReview) lockExit(except int64) error {
	d := v.owners.docket
	cut, busy, err := perstore.LoadExitInterlock(v.ctx, v.Tx, d, except)
	if err != nil {
		return err
	}
	if cut == nil || busy != (per.ExitInterlock{}) || cut.CutKey == nil {
		return ErrConflict
	}
	// 原批准与当前代必须同时吻合。
	page := perstore.ExitPage{ID: cut.ID, Version: cut.Version, Epoch: cut.CutoffEpoch, State: cut.State}
	v.cut = cut
	v.useExitDate(cut)
	v.locked, err = page.Load(v.ctx, v.Tx, d)
	if err != nil {
		return err
	}
	return v.exitDates()
}

// arrangement 改期始终沿用原绑定，不能把提出人当成后续离职经办。
func (v *exitReview) arrangement() per.ExitArrangement {
	c := v.cut
	s := per.ExitSchedule{Tenant: v.Actor.TenantID, Employment: v.job.EmploymentNo, State: c.State, LastDay: c.LastDay.Format(time.DateOnly), Zone: v.team.Book.TimeZone}
	return per.ExitArrangement{ExitSchedule: s, RevisionID: c.RevisionID, CutoffEpoch: c.CutoffEpoch, SubmitBindingID: c.SubmitBindingID}
}

// propose 提交与预览使用同一批候选和依据，真实确认前再次从头核对。
func (v *exitReview) propose(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	v.link = exitLink{Action: q.Action, Original: v.record.ID, Source: v.arrangement(), Submitted: v.Now, Last: q.ExitChange.GetLastDay(), Revoke: q.ExitChange.GetRevoke(), Reason: orgDigest(q.Reason)}
	if err := v.reviewProposal(nil); err != nil {
		return nil, err
	}
	next, err := v.exitDraft()
	if err != nil {
		return nil, err
	}
	// 签署绑定原版本、动作、新日期、说明及候选，排除事务之间变化的时钟。
	v.proof = orgDigest(v.Guard, v.current, v.cut, v.owners.docket.Version, workActor(v.me), q.Action, q.ExitChange, q.Reason, next.fixed.rule, next.pool.routes, v.dates, v.recovery, v.restore)
	if !write {
		out := v.previewReceipt()
		out.TermAxis, out.AssignmentLast, out.TermValue, out.EffectiveOn, out.ExitItems = q.Action, v.link.Last, "", "", nil
		return out, nil
	}
	if q.Proof != v.proof {
		return nil, ErrConflict
	}
	return next.submitExitLink(v, req, q.Reason)
}

// replayExitPermit 旧改动回查只核对当时签署的截止，不按后续改期重新判断。
func (v *exitReview) replayExitPermit(l *exitLink) bool {
	span, err := per.BusinessPeriod(l.Source.LastDay, l.Source.LastDay)
	if err != nil {
		return false
	}
	v.exitDate = span.Until
	return v.authorizedExit(workActor(v.me), l.Action)
}
