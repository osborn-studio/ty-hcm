// 在有效原单上核实已关闭尝试，终审只排除已由互斥检查识别的本次关联单。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	t "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/flow"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// ChangeClosure 在同一雇佣互斥已通过后复用全部未生效与历次尝试核查。
func (v *LockedExit) ChangeClosure(ctx context.Context, tx *ent.Tx, r *ExecutionRecord, c *Closure) error {
	e := v.execution
	if r.Row.ID != e.ID || r.Row.Version != e.Version || e.ResultRef != nil || e.ReceiptKey != nil || e.TerminateCommandID != nil {
		return flow.ErrConflict
	}
	used, err := tx.HcmPerEffect.Query().Where(f.TenantID(e.TenantID), f.Or(f.RevisionID(e.RevisionID), f.ExecutionID(e.ID))).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return flow.ErrConflict
	}
	// 当前指令必须尚未封存，已有取消签署不能与新申请并办。
	if err = r.closeContext(ctx, tx, c); err != nil {
		return err
	}
	if c.Waiting != nil {
		return flow.ErrConflict
	}
	return r.checkAttempts(ctx, tx, c)
}

// ChangeDates 只加载被锁定工作的生效段，已自然结束的支援也要核开始日。
func (v *LockedExit) ChangeDates(ctx context.Context, tx *ent.Tx, w *ExecutionPeriods) (*ent.HcmPerEmployment, per.ExitDateBasis, error) {
	b, err := exitDateRows(ctx, tx, v.job, true)
	return v.job, withExitLocks(b, w), err
}

// ExitPageDates 只读准备和终审复查共用变动来源，查询不提前锁住员工历史。
func ExitPageDates(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment, w *ExecutionPeriods) (per.ExitDateBasis, error) {
	b, err := exitDateRows(ctx, tx, j, false)
	return withExitLocks(b, w), err
}

// exitDateRows 已生效的岗位起日和待遇生效日按原工作取齐。
func exitDateRows(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment, lock bool) (per.ExitDateBasis, error) {
	b := per.ExitDateBasis{First: j.ValidFrom.Format(time.DateOnly), Until: workPeriod(j.ValidFrom, j.ValidUntil).Until}
	sq := tx.HcmPerSegment.Query().Where(s.TenantID(j.TenantID), s.EmploymentID(j.ID), s.ReplacedByIsNil()).Order(ent.Asc(s.FieldID))
	if lock {
		sq.ForUpdate()
	}
	rows, err := sq.All(ctx)
	if err != nil {
		return b, err
	}
	for _, row := range rows {
		b.Effective = append(b.Effective, per.ExitMovement{Kind: row.Kind, Day: row.ValidFrom.Format(time.DateOnly)})
	}
	// 待遇轴和启用锁期都使用半开区间。
	return exitTermDates(ctx, tx, j, exitPageTerms{dates: b, lock: lock})
}

// exitPageTerms 查询共用生效段和待遇轴的读写模式。
type exitPageTerms struct {
	dates per.ExitDateBasis
	lock  bool
}

// exitTermDates 变动日依据同时包括已生效的待遇变动。
func exitTermDates(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment, q exitPageTerms) (per.ExitDateBasis, error) {
	b, lock := q.dates, q.lock
	tq := tx.HcmPerTerm.Query().Where(t.TenantID(j.TenantID), t.EmploymentID(j.ID), t.ReplacedByIsNil()).Order(ent.Asc(t.FieldID))
	if lock {
		tq.ForUpdate()
	}
	terms, err := tq.All(ctx)
	for _, row := range terms {
		b.Effective = append(b.Effective, per.ExitMovement{Kind: row.Axis, Day: row.ValidFrom.Format(time.DateOnly)})
	}
	return b, err
}

// withExitLocks 核准锁期始终使用统一的半开期间。
func withExitLocks(b per.ExitDateBasis, w *ExecutionPeriods) per.ExitDateBasis {
	for _, lock := range w.Locks {
		b.Locked = append(b.Locked, workPeriod(lock.ValidFrom, lock.ValidUntil))
	}
	return b
}
