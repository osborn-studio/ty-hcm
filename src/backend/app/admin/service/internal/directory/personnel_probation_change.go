// 转正只给出状态轴的接续计划，试用计划期限本身不产生变动。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// StatusChange 所有期间含起不含止。写入端仍须在同一事务校验原行。
type StatusChange struct {
	PreviousID    int64           // 原试用行
	Before, After orgfacts.Period // 旧试用期与新正式期
	Value         string          // 新状态
}

// Regularize 只在显式确认后查唯一开放试用状态，用批准日衔接。
func (g MoveGuard) Regularize(rows []*ent.HcmPerTerm) (StatusChange, error) {
	if err := g.ready(); err != nil {
		return StatusChange{}, err
	}
	r := g.Ref
	w := perstore.TermWindow{Tenant: r.Tenant, Employment: r.Job, Day: r.Day, Axis: "STATUS", Value: "REGULAR"}
	old, err := w.Previous(rows)
	if r.Kind != "PROBATION" || err != nil || old == nil || old.ID <= 0 {
		return StatusChange{}, roles.ErrConflict
	}
	// 计划止日既不触发转正，也不改变原试用状态的实际止日。
	before, after, err := per.SplitTransfer(orgfacts.Period{From: old.ValidFrom.Format(time.DateOnly)}, r.Day)
	if err != nil {
		return StatusChange{}, err
	}
	if err = g.conflicts(PayDifference{}, after.Until); err != nil {
		return StatusChange{}, err
	}
	return StatusChange{PreviousID: old.ID, Before: before, After: after, Value: w.Value}, nil
}
