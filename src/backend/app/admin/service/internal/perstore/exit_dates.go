// 待确认离职按原雇佣全段取核准锁期。改期和取消在日期判定时只选实际改写段。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ExitDateReview 由服务端在人员锁内提供办理时点、核准人员别名和已生效变动。
type ExitDateReview struct {
	At        time.Time          // 本次查验时刻。
	Aliases   map[string]string  // 已核实的企业归并关系，空表表示无人归并。
	Effective []per.ExitMovement // 这份工作已生效的全部变动，空切片表示已查无变动。
}

// Load 在原离职单和完整关联账号已锁定后调用，不能将确认后裁短的止日用作原止日。
func (q ExitDateReview) Load(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (per.ExitDateBasis, error) {
	if q.At.IsZero() || q.Aliases == nil || !singleRoots(q.Aliases) || q.Effective == nil {
		return per.ExitDateBasis{}, roles.ErrConflict
	}
	job, err := exitEmployment(ctx, tx, d)
	if err != nil {
		return per.ExitDateBasis{}, err
	}
	// 已确认更正须还原批准前的原雇佣期间，由更正流程另查。
	if job.ExitRef != nil {
		return per.ExitDateBasis{}, roles.ErrConflict
	}
	w := ExecutionPeriods{Business: "EXIT", Companies: []string{job.EmployerKey}, From: job.ValidFrom, Until: job.ValidUntil, Aliases: q.Aliases}
	if err = w.readPeriods(ctx, tx, d, q.At); err != nil {
		return per.ExitDateBasis{}, err
	}
	// 取全段供首次补办推导最早可填日，再由 CheckChange 核对改期或取消。
	span := workPeriod(w.From, w.Until)
	b := per.ExitDateBasis{First: span.From, Until: span.Until, Effective: q.Effective}
	for _, lock := range w.Locks {
		b.Locked = append(b.Locked, workPeriod(lock.ValidFrom, lock.ValidUntil))
	}
	return b, nil
}
