// 首次离职受理与批准按工作原止日核对核准锁期。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// decisionBasis 先核历史依据或首次离职原单，关联单按其自身改写期间判断。
func (t *approvalTicket) decisionBasis(action string) error {
	if action == "APPROVE" && t.body.History != nil {
		_, err := t.historyDigest(t.Value.Version)
		return err
	}
	p := t.body.Term
	if action != "SUBMIT" && action != "APPROVE" || p == nil || p.Axis != "EXIT" || t.body.Replacement != nil || t.body.ExitLink != nil {
		return nil
	}
	return t.checkFirstExit(action, p)
}

// checkFirstExit 正式建稿的送审已由 loadTerm 完整复核，批准时再次查工作、锁期和管理权限接替。
func (t *approvalTicket) checkFirstExit(action string, p *perstore.TermProof) error {
	if t.body.IssuedExit != "" && action == "APPROVE" {
		_, err := t.loadTerm()
		return err
	}
	// 以最后工作日的次日确定当前雇佣，再针对原止日查锁。
	day, err := time.Parse(time.DateOnly, p.Last)
	if err != nil || day.AddDate(0, 0, 1).Format(time.DateOnly) != p.Day {
		return ErrConflict
	}
	v := &termChange{approvalTicket: t, proof: *p, q: perstore.Lookup{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Day: day.AddDate(0, 0, 1)}}
	if err = v.target(); err != nil {
		return err
	}
	if action == "APPROVE" && t.owners != nil {
		if err = v.loadSources(); err != nil {
			return err
		}
	}
	return v.checkExitLocks(day)
}

// checkExitLocks 最后工作日也包含在内，原排他止日及之后不参与。
func (v *termChange) checkExitLocks(last time.Time) error {
	j := v.job
	d := &ent.HcmPerDocket{TenantID: j.TenantID, BookID: v.Actor.BookID}
	r := perstore.ExecutionRecord{Docket: d, At: v.Now}
	w := &perstore.ExecutionPeriods{Business: "EXIT", Companies: []string{j.EmployerKey}, Aliases: v.aliases, From: last, Until: j.ValidUntil}
	if err := r.Periods(v.ctx, v.Tx, w); err != nil {
		return err
	}
	return v.validateExitSpan(w)
}

// validateExitSpan 长期锁与有期限的锁使用同一结束规则。
func (v *termChange) validateExitSpan(w *perstore.ExecutionPeriods) error {
	j := v.job
	b := per.ExitDateBasis{First: j.ValidFrom.Format(time.DateOnly)}
	if j.ValidUntil != nil {
		b.Until = j.ValidUntil.Format(time.DateOnly)
	}
	// 使用半开期间保留无限期锁。
	for _, l := range w.Locks {
		p := orgfacts.Period{From: l.ValidFrom.Format(time.DateOnly)}
		if l.ValidUntil != nil {
			p.Until = l.ValidUntil.Format(time.DateOnly)
		}
		b.Locked = append(b.Locked, p)
	}
	if _, err := b.Check(v.proof.Last); err != nil {
		return ErrConflict
	}
	return nil
}
