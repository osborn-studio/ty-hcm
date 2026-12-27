// 离职确认与更正以同一原工作锁定在用截止，不按员工号或末日猜测安排。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// LockExit 作为独立人员事务的首步，锁内旧签署与新安排不得交叉使用。
func (q DocketPage) LockExit(ctx context.Context, tx *ent.Tx, a roles.Actor, page perstore.ExitPage) (*perstore.LockedExit, error) {
	d, err := q.Lock(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	return page.Load(ctx, tx, d)
}
