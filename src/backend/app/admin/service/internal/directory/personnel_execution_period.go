// 期间和身份障碍由锁内核准事实推导，申请参数不能声明永久失效。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// business 使用冻结表单选择处理方，普通异动与额外任职均在异动范围。
func (t *entryExecution) business() string {
	if t.body.Pair != nil {
		return "RESOLUTION"
	}
	return map[string]string{"entry": "ENTRY", "transfer": "TRANSFER", "exit": "EXIT", "term": "MOVE", "secondment": "MOVE"}[t.row.FormKey]
}

// periods 派出和接收同时重验。权威回查不受后来生效的闭锁阻挡。
func (t *entryExecution) periods(action string) error {
	// 已派发的指令先按原号查结果。
	if action == "CHECK" {
		return nil
	}
	v := t.registered
	var w perstore.ExecutionPeriods
	if err := t.readPeriods(v, &w, v.Instruction.EffectiveDay); err != nil {
		return err
	}
	// 取消只退预留，不改锁定期间。待生效时两签不绑定期间锁，先受阻则由执行版本和状态拒绝。
	if action != "CANCEL" && action != "CONFIRM_CANCEL" {
		t.closing.Periods = w
	}
	if err := t.loadCorrection(action); err != nil {
		return err
	}
	return t.obstacle()
}

// readPeriods 两侧共用同一冻结业务范围，旧执行从原批准单取公司，不能借用当前登录店。
func (t *entryExecution) readPeriods(v *perstore.ExecutionRecord, w *perstore.ExecutionPeriods, day time.Time) error {
	var company string
	if v.Docket != nil {
		company = v.Docket.CompanyKey
	} else if t.record != nil {
		company = t.record.CompanyKey
	}
	if company == "" || day.IsZero() {
		return ErrConflict
	}
	w.Business, w.Aliases = t.business(), t.aliases
	w.Companies, w.From = []string{company}, day
	// 按原单类别确定改写范围，接收方已在送审和执行时校验主账。
	if err := t.periodDates(w); err != nil {
		return err
	}
	if target := t.body.Term.OtherSide(); target != nil {
		w.Companies = append(w.Companies, target.Company)
	}
	return v.Periods(t.ctx, t.Tx, w)
}

// legacyPeriods 在受理和实际发送两次事务内重查当前锁，旧指令没有登记时不得伪造受阻证据。
func (t *entryExecution) legacyPeriods() error {
	if t.row.BusinessDate == nil || t.body.Term != nil && t.term == nil {
		return ErrConflict
	}
	// 身份纠错只按原核准及独立期间依据办理，不改写异动段。
	if p := t.body.Term; t.row.FormKey == "resolution" && p != nil && p.Axis == "RESOLUTION" && p.Resolution != nil && p.Day == t.row.BusinessDate.Format(time.DateOnly) {
		return nil
	}
	return t.rejectLocked(&perstore.ExecutionRecord{Row: t.execution, At: t.Now}, *t.row.BusinessDate)
}

// approvalPeriods 提交读取即将冻结的业务日，接收和批准还需匹配已冻结的日期。
func (t *approvalTicket) approvalPeriods(d *ent.HcmPerDocket, action string) error {
	e := entryExecution{approvalTicket: t}
	if kind := e.business(); kind != "MOVE" && kind != "TRANSFER" {
		return nil
	}
	q, err := t.termLookup()
	if err != nil {
		return err
	}
	// 须在第一次派单前和每次决定时重核两侧，不能用当前店替代另一家公司。
	if action != "SUBMIT" && (t.row.BusinessDate == nil || !t.row.BusinessDate.Equal(q.Day)) {
		return ErrConflict
	}
	if _, err := t.docketCompanies(d); err != nil {
		return err
	}
	return e.rejectLocked(&perstore.ExecutionRecord{Docket: d, At: t.Now}, q.Day)
}

// rejectLocked 送审、接收、批准和旧单派发均不得越过任一侧实际改写段的核准锁。
func (t *entryExecution) rejectLocked(v *perstore.ExecutionRecord, day time.Time) error {
	w := &perstore.ExecutionPeriods{}
	if err := t.readPeriods(v, w, day); err != nil {
		return err
	}
	if len(w.Locks) != 0 {
		return ErrConflict
	}
	return nil
}

// periodDates 资料过期也要能查明离职受阻。只核对原雇佣和主职，不补全执行资格。
func (t *entryExecution) periodDates(w *perstore.ExecutionPeriods) error {
	if t.body.Issued != nil {
		return t.actualPeriod(w)
	}
	p, v := t.body.Term, t.term
	if t.body.Pair != nil {
		return t.pairPeriods(w)
	}
	v, err := t.exitPeriodChange(w, p, v)
	if err != nil {
		return err
	}
	return executionDates(w, p, v)
}

// exitPeriodChange 离职只按当前登记原单还原查锁所需的局部任职变化。
func (t *entryExecution) exitPeriodChange(w *perstore.ExecutionPeriods, p *perstore.TermProof, v *termChange) (*termChange, error) {
	if w.Business != "EXIT" || v != nil {
		return v, nil
	}
	// 不能从请求补录公司、门店及雇佣。
	if p == nil || p.Axis != "EXIT" || p.Company != t.registered.Docket.CompanyKey || p.Store != t.body.Store {
		return nil, ErrConflict
	}
	q := perstore.Lookup{Tenant: t.row.TenantID, Book: t.row.BookID, Store: t.body.Store, Day: w.From}
	v = &termChange{approvalTicket: t.approvalTicket, proof: *p, q: q}
	if err := v.target(); err != nil {
		return nil, err
	}
	// 局部结果只供查锁，不回填 t.term。
	if v.segment.SegmentNo != t.body.Segment {
		return nil, ErrConflict
	}
	return v, nil
}

// executionDates 按冻结业务和属性核对有效日，尚未接入的改期、取消等不得推断期间。
func executionDates(w *perstore.ExecutionPeriods, p *perstore.TermProof, v *termChange) error {
	if w.Business == "ENTRY" && p == nil {
		return nil
	}
	// 异动和离职必须有与指令同日的核准件。
	if p == nil || p.Day != w.From.Format(time.DateOnly) {
		return ErrConflict
	}
	switch w.Business {
	case "EXIT":
		return exitDates(w, p, v)
	case "MOVE":
		return moveDates(w, p)
	case "TRANSFER":
		// 调动从生效日起查，不带额外任职末日。
		if p.Axis == "TRANSFER" && p.Last == "" {
			return nil
		}
	}
	return ErrConflict
}

// exitDates 最后工作日也须核锁。首个不在册日只用于确认截止，不是改写上界。
func exitDates(w *perstore.ExecutionPeriods, p *perstore.TermProof, v *termChange) error {
	last := w.From.AddDate(0, 0, -1)
	// 原雇佣缺失时不能猜测其止日。
	if p.Axis != "EXIT" || p.Last != last.Format(time.DateOnly) || v == nil || v.job == nil {
		return ErrConflict
	}
	// 原止日已是排他上界，空值表示一直有效。
	w.From, w.Until = last, v.job.ValidUntil
	return nil
}

// moveDates 只有支援和兼岗按含末日的任职段核查。
func moveDates(w *perstore.ExecutionPeriods, p *perstore.TermProof) error {
	switch p.Axis {
	case "STATUS", "GRADE", "PAY_BASIS":
		if p.Last == "" {
			return nil
		}
	case "END_PART", "END_SUPPORT":
		return endMoveDates(w, p)
	case "SECONDMENT", "PART_TIME", "RELATION":
		return assignmentMoveDates(w, p)
	}
	return ErrConflict
}

// endMoveDates 提前结束的改写上界覆盖原自然止日为止的剩余期间。
func endMoveDates(w *perstore.ExecutionPeriods, p *perstore.TermProof) error {
	if p.NaturalLast == "" {
		return nil
	}
	last, err := time.Parse(time.DateOnly, p.NaturalLast)
	if err != nil {
		return ErrConflict
	}
	// 原自然止日为包含末日，排他上界取其次日。
	end := last.AddDate(0, 0, 1)
	w.Until = &end
	return nil
}

// assignmentMoveDates 新增兼岗、支援沿用同一自然日截止算法。
func assignmentMoveDates(w *perstore.ExecutionPeriods, p *perstore.TermProof) error {
	if p.Axis == "RELATION" && p.Last == "" {
		return nil
	}
	end, err := additionalEnd(*p)
	if err != nil {
		return ErrConflict
	}
	if !end.IsZero() {
		w.Until = &end
	}
	return nil
}

// obstacle 仅双人核准的有效锁、已核实的永久失权或不可恢复依据允许独立终止。
func (t *entryExecution) obstacle() error {
	c := &t.closing
	switch {
	case len(c.Periods.Locks) > 0:
		c.Cause, c.Permanent = "PER_PERIOD_LOCK", true
	case t.exhaustion != nil:
		c.Cause, c.Permanent = "PER_NUMBER_EXHAUSTED", true
	case t.ended:
		c.Cause, c.Permanent = "PER_IDENTITY_LOST", true
	case t.stop != nil && t.stop.Correction != nil:
		c.Cause, c.Permanent = "PER_BASIS_INVALID", true
	// 旧批准件的永久撤销与当前尚未报到这类临时依赖分别处理。
	case t.facts.Service && t.facts.Permanent && !t.facts.Arrived && t.facts.Evidence != "":
		c.Cause, c.Permanent = "PER_BASIS_INVALID", true
	case t.entryIssue() != "":
		c.Cause = "PER_DEPENDENCY"
	// 提前结束只能记录受阻，退额仍须另行核实。
	case t.term != nil && t.term.end != nil && t.term.end.block != "":
		c.Cause, c.Permanent = t.term.end.block, t.term.end.block != "PER_DEPENDENCY"
	}
	t.obstacleBasis()
	return nil
}

// obstacleBasis 只有实际命中的永久依据才扩展原有受阻摘要。
func (t *entryExecution) obstacleBasis() {
	c := &t.closing
	// 预览不签当前时钟，保留实际批准版本及障碍来源。
	c.Basis = orgDigest(t.registered.Instruction.BasisDigest, c.Cause, c.Permanent, c.Periods.Locks, c.Periods.Policies, t.gate, t.facts, t.registered.Confirmation)
	if t.exhaustion != nil {
		c.Basis = orgDigest(c.Basis, t.exhaustion)
	}
	// 资料纠错须绑定具体异议核实版本，不能沿用旧受阻。
	if t.stop != nil && t.stop.Correction != nil {
		c.Basis = orgDigest(c.Basis, t.stop.Correction)
	}
	// 原提交绑定的结束证据或版本发生变化时，旧受阻不得再签署终止，须重记当前证据。
	if c.Cause == "PER_IDENTITY_LOST" && t.bindingEnd != "" {
		c.Basis = orgDigest(c.Basis, t.bindingEnd)
	}
}

// checkedClosure 阻碍签名必须与本代登记相同。旧版如已可执行，仅允许回到原步骤。
func (t *entryExecution) checkedClosure() bool {
	v, c := t.registered, &t.closing
	if c.Block == nil || c.Block.Digest != c.Basis || c.Cause != t.current.IssueCode {
		return false
	}
	if t.body.Issued == nil && v.Docket.Kind == "ENTRY" && v.Confirmation != nil && v.Confirmation.State == "CONFIRMED" {
		return false
	}
	return true
}

// closeReview 绑定当前批准、经办历史、实际提出和查验人及未生效证据。
func (t *entryExecution) closeReview(qAction, reason string, id int64) flow.PersonnelExecutionReview {
	c := &t.closing
	p := t.reviewExecution(qAction)
	p.Obstacle, p.Verified = c.Cause, c.Cause != ""
	p.Unapplied, p.ClosedThrough, p.Result = true, t.current.AttemptNo, c.Last
	p.Request.Reason, p.Request.CommandID, p.Request.Permanent = reason, id, c.Permanent
	p.Request.EvidenceRef = orgDigest(c.Basis, t.current.Identity, p.Current, t.current.Version, c.Last, reason)
	// 历任经办、核验人及其别名均参与独立处置回避。
	for _, key := range c.Parties.Handlers {
		p.Excluded = append(p.Excluded, t.partyRoot(key))
	}
	for _, key := range c.Parties.Inspectors {
		p.Excluded = append(p.Excluded, t.partyRoot(key))
	}
	if check := t.registered.Inspection; check != nil {
		p.Excluded = append(p.Excluded, t.partyRoot(check.ActorKey))
	}
	t.excludeStopReporter(&p)
	if c.Waiting != nil && qAction == "CONFIRM_CANCEL" {
		t.cancellationActors(&p, c.Waiting)
	}
	return p
}

// excludeStopReporter 入职原绑定终结或资料纠错须由登记人以外的独立处置者复核，不得以新账号自证。
func (t *entryExecution) excludeStopReporter(p *flow.PersonnelExecutionReview) {
	b := t.closing.Block
	lost := t.bindingEnd != "" && t.closing.Cause == "PER_IDENTITY_LOST"
	correction := t.stop != nil && t.stop.Correction != nil
	if b == nil || (!lost && !correction) || p.Request.Action != "TERMINATE" {
		return
	}
	p.Excluded = append(p.Excluded, t.partyRoot(b.ActorKey))
	if b.PrincipalKey != nil {
		p.Excluded = append(p.Excluded, t.partyRoot(*b.PrincipalKey))
	}
}

// cancellationActors 重新核对首人原成员、绑定、自然人和当前两店授权。
func (t *entryExecution) cancellationActors(p *flow.PersonnelExecutionReview, old *ent.HcmPerDecision) {
	a := flow.Actor{MemberID: uint32(old.MemberID), BindingID: old.BindingID, PersonKey: old.ActorKey}
	m := t.team.Members[a.MemberID]
	p.ProposerAuthorized = m != nil && workActor(m) == a && old.PrincipalKey == nil && !t.formerHandler(a) && t.permit(m, "cancel", "execute", "READY")
	p.Proposer = a
	p.Proposer.PersonKey = t.partyRoot(a.PersonKey)
	p.ProposerPrincipal = t.partyRoot(valueOf(old.PrincipalKey))
	p.Request.Action = "CANCEL"
}
