// 类型变更调用正式冲突、锁期和差额规则，批准后不得新抢任何席位。
package directory

import (
	"errors"
	"slices"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// reviewSeats 首次送审后必须已持有所有差额。不得因批准时仍有余量而静默重建。
func (w *relationWork) reviewSeats() error {
	c, err := w.planInputs()
	if err != nil {
		return err
	}
	w.order.Document = w.seatDocument()
	plan, err := w.order.RelationPlan(w.ctx, w.Tx, c, w.needs)
	// 锁期冲突交由执行入口复查实际锁和签署依据，不能在登记受阻之前退出。
	if len(c.Locked) > 0 && errors.Is(err, orgfacts.ErrConflict) {
		return roles.ErrConflict
	}
	if err != nil {
		return seatError(err)
	}
	return w.reconcilePlan(c, plan)
}

// reconcilePlan 旧工作和审批内容不能被名额重算改写。
func (w *relationWork) reconcilePlan(c per.RelationChange, plan per.RelationPlan) error {
	if plan.Relation.Period != c.Application.Period || plan.Status != w.status.ValueKey || plan.Trial != c.Trial {
		return roles.ErrConflict
	}
	hold := len(plan.Seats.Add) > 0
	if w.row.FlowRuleID != nil && hold {
		return roles.ErrConflict
	}
	w.expected = plan.Seats
	w.seat.Reserve = &hold
	return nil
}

// planInputs 已生效的下一段用工类型决定本次排他止日，原状态只读。
func (w *relationWork) planInputs() (per.RelationChange, error) {
	c, err := perstore.RelationReview(w.ctx, w.Tx, w.owners.docket, w.row)
	if err != nil {
		return c, err
	}
	c.Exemptions = w.exemptions
	c.Work, c.Kind, c.Status = rosterSpan(w.job.ValidFrom, w.job.ValidUntil), w.proof.Value, w.status.ValueKey
	if w.status.PlannedUntil != nil {
		c.Trial = rosterSpan(w.status.ValidFrom, w.status.PlannedUntil)
	}
	for _, r := range w.history {
		row := c.Application
		row.ID, row.Period, row.Stage = r.ID, rosterSpan(r.ValidFrom, r.ValidUntil), "EFFECTIVE"
		c.Matters = append(c.Matters, row)
	}
	// 生效和送审均在当前企业锁内重查锁期，不使用前次预览结果。
	err = w.lockDates(&c)
	return c, err
}

// lockDates 限制在实际变更区间，后续已生效变更之后的锁不影响本次申请。
func (w *relationWork) lockDates(c *per.RelationChange) error {
	p := perstore.ExecutionPeriods{Business: "MOVE", Companies: []string{w.proof.Company}, From: w.q.Day, Until: w.previous.ValidUntil, Aliases: w.aliases}
	r := perstore.ExecutionRecord{Docket: w.owners.docket, At: w.Now}
	if err := r.Periods(w.ctx, w.Tx, &p); err != nil {
		return err
	}
	c.LockedComplete = true
	for _, lock := range p.Locks {
		span := rosterSpan(lock.ValidFrom, lock.ValidUntil)
		c.Locked = append(c.Locked, span)
	}
	return nil
}

// matchDelta 沿用、释放和补占同时存在时也逐片核对，不允许受理阶段增加任一差额。
func (w *relationWork) matchDelta(actual per.SeatDelta) error {
	p := w.expected
	if !slices.Equal(p.Add, actual.Add) || !slices.Equal(p.Keep, actual.Keep) || !slices.Equal(p.Release, actual.Release) {
		return ErrConflict
	}
	return nil
}
