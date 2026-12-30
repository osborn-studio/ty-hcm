// 终止只接受本次事务在原单锁内重查的办理事实，不接收用户上传的处置结论。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	job "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	policy "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// EntryStopFacts 预览到签署必须保持一致的到岗、交接和未转实余额。
type EntryStopFacts struct {
	rows       []*ent.HcmPerArrival // 锁内原单事实，仅供本次核实使用
	Correction *ent.HcmPerArrival   // 核实批准资料有误的结论版
	Report     *ent.HcmPerArrival   // 本次实到
	Inspection *ent.HcmPerArrival   // 最近亲验
	Followup   *ent.HcmPerFollowup  // 当日工作核实与交接
	Proof      *ent.HcmPerEvidence  // 已登记的跟进依据
	Number     bool                 // 原号额未使用
	Seat       bool                 // 原席位仍预留
	Exhausted  bool                 // 公司双核号尽且无可沿用旧号
	LockFinal  bool                 // 实到期间确受锁且不存在待核更正
}

// EntryStop 只在实际签署人登录的上下文里交服务层复用独立终止规则。
type EntryStop struct {
	Facts     EntryStopFacts                // 预览绑定的事实
	Record    *perstore.ExecutionRecord     // 原执行
	Closing   perstore.Closure              // 真实阻碍与已核尝试
	Review    flow.PersonnelExecutionReview // 当前处置权及回避
	Epoch     int64                         // 登录授权版本
	Zone      string                        // 账套业务时区
	Authority string                        // 原单、处置人和当前权限摘要
}

// stopPolicy 由服务端在原审批命令中装配。
type stopPolicy struct{}

// actualPeriod 实际报到日早于原计划时也要查锁。号尽只凭当前同公司双核及真实号主。
func (t *entryExecution) actualPeriod(w *perstore.ExecutionPeriods) error {
	d := t.registered.Docket
	first, err := t.Tx.HcmPerArrival.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.CaseID(d.CaseID), a.Kind("REPORT"), a.ActualDayNotNil()).Order(ent.Asc(a.FieldActualDay)).First(t.ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if first != nil && first.ActualDay.Before(w.From) {
		w.From = *first.ActualDay
	}
	// 公司号池和本人号主在同一原单事务中核定。
	q, err := t.staffOrder()
	if err != nil {
		return numberError(err)
	}
	if q == nil {
		return ErrConflict
	}
	t.exhaustion, err = q.Exhausted(t.ctx, t.Tx)
	return numberError(err)
}

// WithEntryStop 不给请求参数开放资格或执行结论。
func WithEntryStop(ctx context.Context, decide func(EntryStop) bool) context.Context {
	return context.WithValue(ctx, stopPolicy{}, decide)
}

// reviewStop 同一预览证据含原件和未用余额，变更后必须重新预览。
func (t *entryExecution) reviewStop(p flow.PersonnelExecutionReview) error {
	decide, ok := t.ctx.Value(stopPolicy{}).(func(EntryStop) bool)
	if !ok || decide == nil || t.stop == nil {
		return ErrConflict
	}
	q := EntryStop{Facts: *t.stop, Record: t.registered, Closing: t.closing, Review: p, Epoch: t.Actor.Epoch, Zone: t.team.Book.TimeZone, Authority: t.proof}
	if !decide(q) {
		return ErrConflict
	}
	return nil
}

// readStop 原单所有代均不能有争议或无法关联的报到。已确认的旧尝试仍需查清出勤。
func (t *entryExecution) readStop() error {
	if t.stop == nil {
		return ErrConflict
	}
	if err := t.stop.ReadVisits(t.stop.rows, t.registered.Docket.RevisionID); err != nil {
		return err
	}
	return t.stopChecks()
}

// stopRows 持锁读取本单全部报到、消息和核实事实。
func (t *entryExecution) stopRows() ([]*ent.HcmPerArrival, error) {
	d := t.registered.Docket
	rows, err := t.Tx.HcmPerArrival.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.CaseID(d.CaseID)).Order(ent.Asc(a.FieldFactNo), ent.Asc(a.FieldID)).ForShare().All(t.ctx)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// ReadVisits 终止和重开共用原修订核对，拒绝未核清的消息与异议。
func (v *EntryStopFacts) ReadVisits(rows []*ent.HcmPerArrival, revision int64) error {
	// 关单与旧单重开都必须先补报真实到店日，不能把已来消息当作缺勤。
	if needsArrivalReport(rows, revision) {
		return ErrConflict
	}
	for _, r := range rows {
		// 终止只处理当前修订事实。
		if r.RevisionID != revision {
			return ErrConflict
		}
		// 核清的消息、异议和结论不参与报到事实判定。
		if arrivalStopIgnore(rows, r) {
			continue
		}
		// 其余事实必须是唯一报到及其后续亲验。
		if !v.consider(r) {
			return ErrConflict
		}
	}
	return nil
}

// stopChecks 有确认却查不到原报到，绝不是未到；已报到须查清当日出勤。
func (t *entryExecution) stopChecks() error {
	if t.stop.Report == nil && t.registered.Confirmation != nil {
		return ErrConflict
	}
	if t.stop.Report != nil {
		if err := t.stop.ReadAttendance(t.ctx, t.Tx, t.registered.Docket); err != nil {
			return err
		}
		if err := t.finalLock(t.stop.Report); err != nil {
			return err
		}
	}
	return t.stopHolds()
}

// unappliedEntry 受理已核清后，再沿同根所有修订查实际建档和发号，不能只凭空回执退回预留。
func (t *entryExecution) unappliedEntry() error {
	tenant := t.registered.Docket.TenantID
	var ids []int64
	for _, r := range t.closing.Parties.Revisions {
		ids = append(ids, r.ID)
	}
	j, err := t.Tx.HcmPerEmployment.Query().Where(job.TenantID(tenant), job.RevisionIDIn(ids...)).Exist(t.ctx)
	if err != nil {
		return err
	}
	// 已发主号、已沿用原号均有实际占用记录。
	owner, err := t.Tx.HcmPerStaffOwner.Query().Where(o.TenantID(tenant), o.RevisionIDIn(ids...)).Exist(t.ctx)
	if err != nil {
		return err
	}
	used, err := t.Tx.HcmPerStaffUse.Query().Where(u.TenantID(tenant), u.RevisionIDIn(ids...)).Exist(t.ctx)
	if err == nil && (j || owner || used || len(ids) == 0) {
		return ErrConflict
	}
	return err
}

// finalLock 已双核的锁还要在实到日起持续有效，没有正在办理的更正或解除。
func (t *entryExecution) finalLock(r *ent.HcmPerArrival) error {
	w := t.closing.Periods
	if len(w.Locks) == 0 {
		return nil
	}
	var keys []string
	for _, p := range w.Policies {
		keys = append(keys, p.PolicyKey)
	}
	pending, err := t.Tx.HcmPerPolicy.Query().Where(policy.TenantID(r.TenantID), policy.Kind("APPROVAL"), policy.PolicyKeyIn(keys...), policy.State("REQUESTED")).Exist(t.ctx)
	if err != nil || pending {
		return err
	}
	// 预定解锁或仅挡住原计划期间，均不能作为实到日永久障碍。
	for _, l := range w.Locks {
		if l.RevokedAt == nil && (l.ValidUntil == nil || l.ValidUntil.After(*r.ActualDay)) {
			t.stop.LockFinal = true
		}
	}
	return nil
}

// consider 查验只能沿用本次报告，不同日期的多条实到或来店消息先核实。
func (v *EntryStopFacts) consider(r *ent.HcmPerArrival) bool {
	if r.ActualDay == nil || r.ProofRef == "" || r.BasisDigest == "" {
		return false
	}
	if r.Kind == "REPORT" && v.Report == nil && r.PriorID == nil {
		v.Report = r
		return true
	}
	p := v.Report
	if p == nil || r.Kind != "INSPECT" || r.InspectedAt == nil || valueOf(r.PriorID) != p.ID || r.EpisodeKey != p.EpisodeKey || !p.ActualDay.Equal(*r.ActualDay) {
		return false
	}
	v.Inspection = r
	return true
}

// ReadAttendance 只读本次报到当日、尚未被更正的出勤核实和交接，不把投递完成当作结清。
func (v *EntryStopFacts) ReadAttendance(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	r := v.Report
	row, err := tx.HcmPerFollowup.Query().Where(f.TenantID(d.TenantID), f.BookID(d.BookID), f.CaseID(d.CaseID), f.RevisionID(d.RevisionID),
		f.SubjectKey(d.SubjectKey), f.CompanyKey(d.CompanyKey), f.EpisodeKey(r.EpisodeKey), f.ArrivalID(r.ID), f.EmploymentIDIsNil(),
		f.Kind("ATTENDANCE"), f.FromDay(*r.ActualDay), f.UntilDay(r.ActualDay.AddDate(0, 0, 1)), f.SupersededAtIsNil()).ForShare().Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	// 跟进必须包含原登记凭据，不能把孤立的待处理行当作已核实。
	proof, err := tx.HcmPerEvidence.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID),
		e.FollowupID(row.ID), e.Edition(row.Edition), e.ProofKind("REGISTER")).ForShare().Only(ctx)
	if err != nil {
		return err
	}
	v.Followup, v.Proof = row, proof
	return nil
}

// stopHolds 同修订用过的号或已生效的席位须先查清，不得以终止覆盖。
func (t *entryExecution) stopHolds() error {
	if err := t.unappliedEntry(); err != nil {
		return err
	}
	seats, err := t.seatDocument().ClosingSeats(t.ctx, t.Tx)
	if err != nil {
		return seatError(err)
	}
	t.stop.Seat = len(seats) > 0
	return t.stopNumber(t.registered.Docket)
}

// stopNumber 首次写入和预览都不能消费已经归还的号额。
func (t *entryExecution) stopNumber(d *ent.HcmPerDocket) error {
	hold, err := t.Tx.HcmPerNumberHold.Query().Where(h.TenantID(d.TenantID), h.CaseID(d.CaseID), h.RevisionID(d.RevisionID)).ForShare().Only(t.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if hold.OwnerID != nil || hold.State == "USED" {
		return ErrConflict
	}
	t.stop.Number = hold.EndedAt == nil
	return nil
}

// references 正式终止沿用原报到和逐日跟进的凭据，未到不补写报到或未入职决定。
func (v EntryStopFacts) references() map[string]any {
	p := map[string]any{"state": "ABSENT", "returnSeat": v.Seat, "returnNumber": v.Number}
	if v.Report != nil {
		p["state"], p["report"] = v.Report.Kind, v.Report.ID
		p["handoff"], p["evidence"] = v.Followup.ID, v.Proof.ID
		// 独立核实且实到期间被锁时，另留接续依据。
		if v.LockFinal {
			p["lockedHandoff"] = v.LockedHandoffDigest()
		}
	}
	if v.Correction != nil {
		p["correction"] = v.Correction.ID
	}
	if v.Inspection != nil {
		p["inspection"] = v.Inspection.ID
	}
	return p
}

// LockedHandoffDigest 按原报到、当前交接版和登记证据复核独立锁期终止，避免依赖 JSON 存储顺序。
func (v EntryStopFacts) LockedHandoffDigest() string {
	if v.Report == nil || v.Followup == nil || v.Proof == nil {
		return ""
	}
	return orgDigest("LOCKED_HANDOFF", v.Report.RevisionID, v.Report.ID, v.Followup.ID, v.Followup.Edition, v.Proof.ID, v.Proof.Digest)
}
