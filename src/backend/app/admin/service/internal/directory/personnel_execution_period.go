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
	return map[string]string{"entry": "ENTRY", "transfer": "TRANSFER", "exit": "EXIT", "term": "MOVE", "secondment": "MOVE"}[t.row.FormKey]
}

// periods 派出和接收同时重验。权威回查不受后来生效的闭锁阻挡。
func (t *entryExecution) periods(action string) error {
	// 已派发的指令先按原号查结果。
	if action == "CHECK" {
		return nil
	}
	v, w := t.registered, &t.closing.Periods
	w.Business, w.Aliases = t.business(), t.aliases
	w.Companies, w.From = []string{v.Docket.CompanyKey}, v.Instruction.EffectiveDay
	// 按原单类别确定改写范围，接收方已在送审和执行时校验主账。
	if err := t.periodDates(w); err != nil {
		return err
	}
	if target := t.body.Term.OtherSide(); target != nil {
		w.Companies = append(w.Companies, target.Company)
	}
	// 两侧任一核准锁命中均阻断整单。
	if err := v.Periods(t.ctx, t.Tx, w); err != nil {
		return err
	}
	return t.obstacle()
}

// periodDates 资料过期也要能查明离职受阻。只核对原雇佣和主职，不补全执行资格。
func (t *entryExecution) periodDates(w *perstore.ExecutionPeriods) error {
	p, v := t.body.Term, t.term
	if w.Business == "EXIT" && v == nil {
		// 只认当前登记原单中的公司、门店及雇佣，不能从请求补录。
		if p == nil || p.Axis != "EXIT" || p.Company != t.registered.Docket.CompanyKey || p.Store != t.body.Store {
			return ErrConflict
		}
		q := perstore.Lookup{Tenant: t.row.TenantID, Book: t.row.BookID, Store: t.body.Store, Day: w.From}
		v = &termChange{approvalTicket: t.approvalTicket, proof: *p, q: q}
		if err := v.target(); err != nil {
			return err
		}
		// 此局部结果只供查锁，不回填 t.term，仍须补齐原依赖才可恢复。
		if v.segment.SegmentNo != t.body.Segment {
			return ErrConflict
		}
	}
	return executionDates(w, p, v)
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
	case t.ended:
		c.Cause, c.Permanent = "PER_IDENTITY_LOST", true
	case t.facts.Service && t.facts.Permanent && !t.facts.Arrived && t.facts.Evidence != "":
		c.Cause, c.Permanent = "PER_BASIS_INVALID", true
	case t.entryIssue() != "":
		c.Cause = "PER_DEPENDENCY"
	}
	// 提前结束的当前规则只允许记录受阻，退额仍须另行核实。
	if c.Cause == "" && t.term != nil && t.term.end != nil && t.term.end.block != "" {
		c.Cause, c.Permanent = t.term.end.block, t.term.end.block != "PER_DEPENDENCY"
	}
	// 预览不签当前时钟，保留实际批准版本及障碍来源。
	c.Basis = orgDigest(t.registered.Instruction.BasisDigest, c.Cause, c.Permanent, c.Periods.Locks, c.Periods.Policies, t.gate, t.facts, t.registered.Confirmation)
	// 原提交绑定的结束证据或版本发生变化时，旧受阻不得再签署终止，须重记当前证据。
	if c.Cause == "PER_IDENTITY_LOST" && t.bindingEnd != "" {
		c.Basis = orgDigest(c.Basis, t.bindingEnd)
	}
	return nil
}

// checkedClosure 阻碍签名必须与本代登记相同。旧版如已可执行，仅允许回到原步骤。
func (t *entryExecution) checkedClosure() bool {
	v, c := t.registered, &t.closing
	if c.Block == nil || c.Block.Digest != c.Basis || c.Cause != t.current.IssueCode {
		return false
	}
	if v.Docket.Kind == "ENTRY" && v.Confirmation != nil && v.Confirmation.State == "CONFIRMED" {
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
	t.excludeBindingReporter(&p)
	if c.Waiting != nil && qAction == "CONFIRM_CANCEL" {
		t.cancellationActors(&p, c.Waiting)
	}
	return p
}

// excludeBindingReporter 入职原绑定终结须由登记人以外的独立处置者复核，不得以新账号自证。
func (t *entryExecution) excludeBindingReporter(p *flow.PersonnelExecutionReview) {
	b := t.closing.Block
	if b == nil || t.bindingEnd == "" || t.closing.Cause != "PER_IDENTITY_LOST" || p.Request.Action != "TERMINATE" {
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
	p.ProposerAuthorized = m != nil && workActor(m) == a && old.PrincipalKey == nil && t.permit(m, "cancel", "execute", "READY")
	p.Proposer = a
	p.Proposer.PersonKey = t.partyRoot(a.PersonKey)
	p.ProposerPrincipal = t.partyRoot(valueOf(old.PrincipalKey))
	p.Request.Action = "CANCEL"
}
