// 名单启用的试算与落库共用同一岗位编制和原占用。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// OpeningCapacity 在持有企业锁时读完整额度，不创建预留。
func (q SeatOrder) OpeningCapacity(ctx context.Context, tx *ent.Tx, g *perstore.OpeningGroup) error {
	limits, err := q.limits(ctx, tx)
	if err != nil {
		return err
	}
	ledger, err := q.ledger(ctx, tx)
	if err != nil {
		return err
	}
	g.Limits, g.Seats = limits, ledger.parts
	return nil
}
