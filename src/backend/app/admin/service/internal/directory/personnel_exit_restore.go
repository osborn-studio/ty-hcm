// 只允许从最新确认向后更正，提交和终审分别重读人员、范围和实际可用名额。
package directory

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
)

// exitRestore 签名涵盖日期和真实占用，流程判定另保留核查时刻。
type exitRestore struct {
	Exemption   []string                  `json:",omitempty"` // 原主岗免占凭据。
	AppliedDays []exitItemRef             // 补回期间内已有实际采用回执的原明细。
	record      *perstore.ExecutionRecord // 同一事务已核验的指令。
	Primary     *ent.HcmPerSegment        // 截止时的原主岗。
	Seats       data.ExitSeats            // 仅主岗需补的右侧期间。
	Scope       string                    // 当前双方及受影响工作。
	Until       *time.Time                // 恢复后的实际首个失效日。
	Active      bool                      // 实际日仍须恢复在职。
	check       perstore.ExitCorrection   // 提交、批准及执行共用的专业判定。
}

// restoreApproval 原离职审批权不能替代更正批准权。
func (t *approvalTicket) restoreApproval(q *policy.Request) {
	if l := t.body.ExitLink; l != nil && l.Action == "RESTORE_EXIT" && q.Action == "exit_approve" {
		q.Action = "restore_exit_approve"
	}
}

// reviewProposal 未确认的关联改动和已确认后的更正按不同原状态核实。
func (v *exitReview) reviewProposal(t *approvalTicket) error {
	a := workActor(v.me)
	if t != nil {
		a = t.Value.Submitter
	}
	if v.link.Action != "RESTORE_EXIT" {
		if err := v.checkChange(a); err != nil || t == nil {
			return err
		}
		return v.changeSigners(t)
	}
	if v.current.State != "APPLIED" || v.link.Source != v.arrangement() || v.job.ExitRef == nil || v.job.ValidUntil == nil || !v.authorizedExit(a, v.link.Action) {
		return ErrConflict
	}
	return v.reviewConfirmed(t, a)
}

// reviewConfirmed 每个阶段重新核查原先的自然终点与最新现卡。
func (v *exitReview) reviewConfirmed(t *approvalTicket, a flow.Actor) error {
	if err := v.confirmedBasis(); err != nil {
		return err
	}
	if err := v.recoverExit(a); err != nil {
		return err
	}
	// 不用新审批人或新绑定代替更正经办人的当下资格。
	v.applicant = a
	v.restore = &exitRestore{Active: v.link.Revoke || v.link.Last >= v.recovery.Day.Format(time.DateOnly)}
	if err := v.restorePlan(); err != nil {
		return err
	}
	if err := v.appliedDays(); err != nil {
		return err
	}
	return v.reviewSignatures(t)
}

// exitConfirmedFacts 原确认的生效日期与原雇佣的自然止日不随历史更正变化。
type exitConfirmedFacts struct {
	Items []exitItemUse          `json:"items"` // 已接续事项及原有逐日投递。
	Seats []*ent.HcmPerSeat      `json:"seats"` // 截止前的完整席位期间。
	Prior *ent.HcmPerExitCurrent `json:"prior"` // 办成时核准的截止。
	Until *string                `json:"until"` // 空串代表开放期间。
}

// confirmationFacts 更正和原确认回查共用已封存的原始凭据。
func (v *exitReview) confirmationFacts() (*exitConfirmedFacts, error) {
	r := v.row
	row, err := v.Tx.HcmPerEvidence.Query().Where(ev.TenantID(r.TenantID), ev.BookID(r.BookID), ev.RevisionID(r.ID),
		ev.EventKey(fmt.Sprintf("EXIT_CONFIRM-%d-1", v.execution.ID)), ev.Edition(1)).Only(v.ctx)
	if err != nil {
		return nil, termLookupError(err)
	}
	var b exitConfirmedFacts
	if json.Unmarshal(row.Basis, &b) != nil || b.Until == nil || b.Prior == nil || b.Prior.RevisionID != r.ID || b.Prior.LastDay.IsZero() {
		return nil, ErrConflict
	}
	return &b, nil
}

// confirmedBasis 原执行封存后只取首次确认冻结的自然期间，不借新的离职结果改写旧批准。
func (v *exitReview) confirmedBasis() error {
	b, err := v.confirmationFacts()
	if err != nil {
		return err
	}
	if b.Prior.ID != v.cut.ID || !v.job.ValidUntil.Equal(v.cut.LastDay.AddDate(0, 0, 1)) {
		return ErrConflict
	}
	v.dates.Until = *b.Until
	v.beforeSeats = b.Seats
	if v.dates.CheckChange(v.arrangement().LastDay, v.link.Last) != nil {
		return ErrConflict
	}
	return nil
}

// restorePlan 只补原主岗，已结束兼岗和支援不能充当原主岗。
func (v *exitReview) restorePlan() error {
	x, r := v.restore, v.recovery
	for _, s := range r.Segments {
		if s.EmploymentID == v.job.ID && s.Kind == "PRIMARY" && s.ValidUntil != nil && s.ValidUntil.Equal(r.From) {
			if x.Primary != nil {
				return ErrConflict
			}
			x.Primary = s
		}
	}
	if x.Primary == nil {
		return ErrConflict
	}
	return v.reviewSpan()
}

// reviewSpan 当天或将来重新待确认，编制仍须保留至自然止日。
func (v *exitReview) reviewSpan() error {
	x, r := v.restore, v.recovery
	span := orgfacts.Period{From: r.From.Format(time.DateOnly), Until: v.dates.Until}
	if !x.Active {
		last, err := per.BusinessPeriod(v.link.Last, v.link.Last)
		if err != nil {
			return ErrConflict
		}
		span.Until = last.Until
	}
	if _, _, err := per.BusinessDates(span, true); err != nil {
		return ErrConflict
	}
	if span.Until != "" {
		// BusinessDates 已经确认日期有效。
		end, _ := time.Parse(time.DateOnly, span.Until)
		x.Until = &end
	}
	return v.reviewSeats(span)
}

// reviewSeats 主岗额度按原岗位和单位逐日计算，拒绝借他人历史实占。
func (v *exitReview) reviewSeats(span orgfacts.Period) error {
	x, p := v.restore, v.restore.Primary
	var w perstore.ExitWork
	if err := w.Load(v.ctx, v.Tx, v.job); err != nil {
		return err
	}
	if p.SeatExempt {
		if len(w.Exemption) != 1 {
			return ErrConflict
		}
		x.Exemption = w.Exemption
		return nil
	}
	return v.reviewReleasedSeats(span, w)
}

// reviewReleasedSeats 只允许上次确认收短的末片与新增额无缝相接。
func (v *exitReview) reviewReleasedSeats(span orgfacts.Period, w perstore.ExitWork) error {
	x, p := v.restore, v.restore.Primary
	for _, s := range w.Seats {
		if valueOf(s.SegmentID) == p.ID && s.ValidUntil != nil && s.ValidUntil.Equal(v.recovery.From) && matchesOriginal(p, s) {
			x.Seats.Prior = s
		}
	}
	if x.Seats.Prior == nil || !v.originalCoverage(p, w.Seats) {
		return ErrConflict
	}
	// 预览期不写预占，落地时使用更正修订追加同一段的差额。
	n := per.SeatNeed{Job: p.SegmentNo, Quota: p.QuotaKey, Kind: p.Kind, Period: span, FTE: p.Fte}
	x.Seats.Document, x.Seats.Primary = v.seatDocument(), p
	x.Seats.Job = data.SeatJob{Need: n, Company: v.job.EmployerKey, OrgID: p.OrgID, Position: p.PositionKey, Share: p.ShareKey, Occupancy: p.OccupancyKey}
	return seatError(x.Seats.Review(v.ctx, v.Tx))
}

// reviewSignatures 只有回到待确认才要求双方同时具备离职资格。
func (v *exitReview) reviewSignatures(t *approvalTicket) error {
	x, r := v.restore, v.recovery
	dual := x.Active && !v.link.Revoke
	if !v.exitScope(v.applicant, "restore_exit", "submit", "DRAFT") || dual && !v.exitScope(v.applicant, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	x.Scope = orgDigest(v.Guard, r.Jobs, r.Segments, v.applicant, workActor(v.me))
	q := perstore.ExitCorrection{ExitOrigin: v.origin(), Last: v.link.Last, Revoke: v.link.Revoke, Dates: v.dates, Day: r.Day.Format(time.DateOnly), Scope: orgDigest(r.Jobs, r.Segments),
		Materials: orgDigest(r.Profiles), Primary: formalAssignment(x.Primary, v.job, v.owners.docket.SubjectKey), Capacity: x.Seats.Job.Need.Period, Exempt: x.Primary.SeatExempt, Applicant: v.applicant, Dual: dual}
	q.Card = r.CardRef()
	// 审批阶段才引入真正选中的独立审批人。
	stage := "SUBMIT"
	if t != nil {
		stage = "APPROVE"
		if err := v.checkSigner(t, &q); err != nil {
			return err
		}
	}
	x.check = q
	_, err := v.locked.Correction(q, stage)
	return err
}

// checkSigner 更正必须一步，委托时实际人和原应办人都必须完整覆盖恢复范围。
func (v *exitReview) checkSigner(t *approvalTicket, q *perstore.ExitCorrection) error {
	if t.pool == nil || t.pool.chosen == nil || t.Value.Frozen.Steps != 1 || !t.openClaim() || t.pool.chosen.Candidate.Assignee != workActor(v.me) {
		return ErrConflict
	}
	if err := v.requireExitCheck(t); err != nil {
		return err
	}
	q.Checked = v.checked
	c := t.pool.chosen.Candidate
	// 取当前签署人和原代理链完整授权。
	for _, a := range []flow.Actor{c.Assignee, c.Principal} {
		if !v.exitScope(a, "restore_exit_approve", "approve", "PENDING") || q.Dual && !v.exitScope(a, "approve", "approve", "PENDING") {
			return ErrForbidden
		}
	}
	q.Checker, q.Rule = c.Assignee, t.Value.Frozen
	if c.Assignee != c.Principal {
		q.Principal = c.Principal.PersonKey
	}
	q.Handlers = t.exitHandlers()
	return nil
}

// exitHandlers 原经办和本次签署人按同一自然人根完整回避。
func (t *approvalTicket) exitHandlers() []string {
	var handlers []string
	for person := range t.owners.people {
		handlers = append(handlers, person)
	}
	slices.Sort(handlers)
	return handlers
}

// originalCoverage 空片不能反推出当时的上界，须从本次确认前像还原整段占用。
func (v *exitReview) originalCoverage(p *ent.HcmPerSegment, rows []*ent.HcmPerSeat) bool {
	var originals []*ent.HcmPerSeat
	for _, r := range v.beforeSeats {
		if valueOf(r.SegmentID) == p.ID && (r.ValidUntil == nil || r.ValidFrom.Before(*r.ValidUntil)) {
			originals = append(originals, r)
		}
	}
	// 旧确认没有空片，不调整原件的兼容范围。
	for _, r := range rows {
		if valueOf(r.SegmentID) == p.ID && r.ValidUntil != nil && r.ValidUntil.Equal(r.ValidFrom) {
			return v.coveredBefore(*p, originals)
		}
	}
	return true
}

// coveredBefore 使用原自然止日验证原件相邻完整。
func (v *exitReview) coveredBefore(original ent.HcmPerSegment, originals []*ent.HcmPerSeat) bool {
	original.ValidUntil = nil
	if v.dates.Until != "" {
		until, err := time.Parse(time.DateOnly, v.dates.Until)
		if err != nil {
			return false
		}
		original.ValidUntil = &until
	}
	slices.SortFunc(originals, func(a, b *ent.HcmPerSeat) int { return a.ValidFrom.Compare(b.ValidFrom) })
	return coveredOriginal(&original, originals)
}
