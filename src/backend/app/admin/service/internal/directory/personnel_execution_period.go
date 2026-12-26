// 期间和身份障碍由锁内核准事实推导，申请参数不能声明永久失效。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"time"
)

// business 使用冻结表单选择处理方，普通异动与额外任职均在异动范围。
func (t *entryExecution) business() string {
	return map[string]string{"entry": "ENTRY", "transfer": "TRANSFER", "exit": "EXIT", "term": "MOVE", "secondment": "MOVE"}[t.row.FormKey]
}

// periods 派出和接收同时重验。权威回查不受后来生效的闭锁阻挡。
func (t *entryExecution) periods(action string) error {
	if action == "CHECK" {
		return nil
	}
	v, w := t.registered, &t.closing.Periods
	w.Business, w.Aliases = t.business(), t.aliases
	w.Companies, w.Books, w.From = []string{v.Docket.CompanyKey}, []int64{v.Docket.BookID}, v.Instruction.EffectiveDay
	if t.body.Term != nil {
		if dest := t.body.Term.Target; dest != nil {
			w.Companies = append(w.Companies, dest.Company)
			books, err := t.receivingBooks(dest.Store, w.From)
			if err != nil {
				return err
			}
			w.Books = append(w.Books, books...)
		}
		if last := t.body.Term.Last; last != "" {
			day, err := time.Parse(time.DateOnly, last)
			if err != nil || day.Before(w.From) {
				return ErrConflict
			}
			until := day.AddDate(0, 0, 1)
			w.Until = &until
		}
	}
	if err := v.Periods(t.ctx, t.Tx, w); err != nil {
		return err
	}
	return t.obstacle()
}

// receivingBooks 按接收店组织历史和主核算映射确定实际账套。
func (t *entryExecution) receivingBooks(store string, day time.Time) ([]int64, error) {
	id, err := per.PlatformID(store)
	if err != nil {
		return nil, ErrConflict
	}
	x := &localEntry{entryExecution: t}
	x.rows.OrgID, x.proofRow.Arrival = int64(id), day.Format(time.DateOnly)
	plan, err := x.organization()
	if err != nil {
		return nil, err
	}
	links, err := x.bookLinks()
	if err != nil {
		return nil, err
	}
	span, err := per.BusinessPeriod(day.Format(time.DateOnly), day.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	a := orgfacts.Assignment{TenantID: t.Actor.TenantID, OrgID: id, Period: span}
	books, err := per.ExpandBooks(a, plan, "HR", links)
	return primaryBookIDs(books), err
}

// primaryBookIDs 只保留可办理的主账，集团统计账不产生写入锁范围。
func primaryBookIDs(rows []per.PrimaryBook) []int64 {
	var ids []int64
	for _, row := range rows {
		if !row.GroupOnly {
			ids = append(ids, row.BookID)
		}
	}
	return ids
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
	// 预览不签当前时钟，保留实际批准版本及障碍来源。
	c.Basis = orgDigest(t.registered.Instruction.BasisDigest, c.Cause, c.Permanent, c.Periods.Locks, c.Periods.Policies, t.gate, t.facts, t.registered.Confirmation)
	return nil
}

// changedBlock 同代仍有阻碍时，只允许摘要或类别已变化的新登记。
func (t *entryExecution) changedBlock() bool {
	c := &t.closing
	return t.current.State == "BLOCKED" && c.Block != nil && (c.Block.Digest != c.Basis || c.Cause != t.current.IssueCode)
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
	for _, key := range c.Parties.Handlers {
		p.Excluded = append(p.Excluded, t.partyRoot(key))
	}
	for _, key := range c.Parties.Inspectors {
		p.Excluded = append(p.Excluded, t.partyRoot(key))
	}
	if check := t.registered.Inspection; check != nil {
		p.Excluded = append(p.Excluded, t.partyRoot(check.ActorKey))
	}
	if c.Waiting != nil && qAction == "CONFIRM_CANCEL" {
		t.cancellationActors(&p, c.Waiting)
	}
	return p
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
