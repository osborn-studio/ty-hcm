// 用工变更和调岗复用同一套工资组合、金额授权、密封和生效处理。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// validRelationPay 不换组时不得利用用工变更单独调薪。
func validRelationPay(q *api.PersonnelRelationRequest) bool {
	if q.PayGroup == "" {
		return q.Amount == nil && q.PayPolicyKey == ""
	}
	return per.TermReference(q.PayGroup) && (q.PayPolicyKey == "" || per.TermReference(q.PayPolicyKey)) && (q.Amount == nil || per.ValidSalaryAmount(q.GetAmount()))
}

// positionsAndGroup 先核实逐岗期间和支援，再核对主岗的待遇依据。
func (w *relationWork) positionsAndGroup() error {
	if err := w.positions(); err != nil {
		return err
	}
	r := w.body.Payroll
	if r == nil {
		return nil
	}
	// 显式选择原工资组时，仍按未换组处理。
	if r.Group == w.segment.PayGroup {
		if r.NewAmount || r.Key != "" {
			return ErrInvalid
		}
		w.body.Payroll = nil
		return nil
	}
	return w.newRelationGroup()
}

// newRelationGroup 长期待遇不能跨过本次未覆盖的下一段已生效主岗或类型。
func (w *relationWork) newRelationGroup() error {
	r := w.body.Payroll
	if w.segment.ValidUntil != nil || w.previous.ValidUntil != nil {
		return ErrConflict
	}
	q := perstore.DutyRequest{Company: w.job.EmployerKey, Group: r.Group, PayrollKey: r.Key}
	f, err := w.q.Duty(w.ctx, w.Tx.Client(), q)
	if err != nil {
		return err
	}
	return w.reviewRelationGroup(f)
}

// reviewRelationGroup 只在本事务构造独立的待遇轴，不能替换用工类型轴的旧版本。
func (w *relationWork) reviewRelationGroup(f *perstore.DutyFacts) error {
	s := w.segment
	if f.Duty.ValidUntil != nil || f.Payroll.ValidUntil != nil || f.Worksite != s.WorksiteKey || f.Zone != s.SiteZone {
		return perstore.ErrDutyMissing
	}
	g := *w.termChange
	g.proof.Target = &perstore.TransferTarget{EntryProof: f.EntryProof, Object: w.body.Object}
	g.proof.Target.Position, g.proof.Target.Quota, g.proof.Target.Relation = s.PositionKey, s.QuotaKey, w.proof.Value
	g.selectPayroll(f)
	// 冻结责任与工资组合两个版本，提交、审批及生效均会重算。
	g.digest = orgDigest(w.digest, f.Duty.ID, f.Duty.Digest, f.Payroll.ID, f.Payroll.Digest)
	if err := g.transferSalary(); err != nil {
		return err
	}
	w.group, w.digest, w.salary = &g, g.digest, g.salary
	return nil
}

// writeRelationGroup 待遇、类型、任职、实占和薪酬交接必须一起提交。
func (w *relationWork) writeRelationGroup(log *changeBatch) error {
	if w.group == nil {
		return nil
	}
	return w.group.writeGroup(log, 0)
}

// keepPrimary 原实占切段不新增编制需求，按原席位逐片接续。
func (c *relationSeats) keepPrimary(w *relationWork, p *transferPart) {
	c.splitPost(p, w.q.Day)
	c.release = append(c.release, p.Seats...)
	c.numbers = append(c.numbers, w.continuation(p.Post))
	for _, s := range p.Seats {
		if s.ValidUntil == nil || s.ValidUntil.After(w.q.Day) {
			c.retained = append(c.retained, s)
		}
	}
}

// carryPrimary 原席位原样交给整单转实，禁止重新扣额。
func (c *relationSeats) carryPrimary(w *relationWork) error {
	if len(c.retained) == 0 {
		return nil
	}
	return w.continueUnits(c.retained, seatContinuation{w.q.Day, w.continuation(w.segment), w.segment.OccupancyKey})
}
