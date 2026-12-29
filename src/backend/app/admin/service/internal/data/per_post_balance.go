// 批量预览岗位沿用整单送审读取和计算，绝不写预留。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"time"
)

// PostBalances 只读页面在同一事务加载企业全量占用。
func PostBalances(ctx context.Context, tx *ent.Tx, posts []*ent.HcmPerPostVersion, day time.Time) ([]per.SeatBalance, error) {
	return PostBalancesAt(ctx, tx, posts, func(*ent.HcmPerPostVersion) time.Time { return day })
}

// PostBalancesAt 同一批岗位使用各店雇主核准的启用日。
func PostBalancesAt(ctx context.Context, tx *ent.Tx, posts []*ent.HcmPerPostVersion, at func(*ent.HcmPerPostVersion) time.Time) ([]per.SeatBalance, error) {
	if len(posts) == 0 {
		return nil, nil
	}
	q := SeatOrder{Document: SeatDocument{TenantID: posts[0].TenantID, BookID: posts[0].BookID}}
	// 空工作键不可能借用任何已有段。
	for _, p := range posts {
		day := at(p)
		span := orgfacts.Period{From: day.Format(time.DateOnly), Until: day.AddDate(0, 0, 1).Format(time.DateOnly)}
		need := per.SeatNeed{Period: span, Quota: p.QuotaKey}
		q.Jobs = append(q.Jobs, SeatJob{Need: need, Company: p.CompanyKey, Position: p.PositionKey, OrgID: p.OrgID, Share: p.QuotaKey, Occupancy: p.QuotaKey})
	}
	// 批量加载同一组岗位的已核额度和全部占用。
	limits, err := q.limits(ctx, tx)
	if err != nil {
		return nil, err
	}
	ledger, err := q.ledger(ctx, tx)
	if err != nil {
		return nil, err
	}
	return q.balances(limits, ledger)
}

// balances 只在内存计算本页，顺序和岗位一致。
func (q SeatOrder) balances(limits []per.SeatLimit, l seatLedger) ([]per.SeatBalance, error) {
	out := make([]per.SeatBalance, len(q.Jobs))
	for i, j := range q.Jobs {
		b, err := j.Need.Balance(limits, l.parts, l.held)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}
