// 已确认离职只补主岗差额。按现有整岗名册和全部实际单位试算，不合格整单回滚。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ExitSeats 在原主岗上补新增期间，保留已退的历史切片。
type ExitSeats struct {
	Primary  *ent.HcmPerSegment // 原主岗首次采用的核准依据。
	Document SeatDocument       // 只使用更正受理的编号。
	Job      SeatJob            // 原岗位与应补期间。
	Prior    *ent.HcmPerSeat    // 已核过的末片。
	Parts    []per.SeatPart     // 实际补额，含每一日。
	Fixed    string             // 只在旧制原单位适用时有值。
}

// Review 用整单台账和在锁额度重算，不能拆开后只审有缺口的日期。
func (x *ExitSeats) Review(ctx context.Context, tx *ent.Tx) error {
	q := SeatOrder{Document: x.Document, Jobs: []SeatJob{x.Job}}
	limits, err := x.limits(ctx, tx, &q)
	if err != nil {
		return err
	}
	ledger, err := q.ledger(ctx, tx)
	if err != nil {
		return err
	}
	delta, err := q.plan(ledger, limits)
	if err != nil {
		return err
	}
	// 只有确认曾释放的右侧空档允许补回。
	if len(delta.Add) == 0 || len(delta.Keep) != 0 || len(delta.Release) != 0 {
		return orgfacts.ErrConflict
	}
	x.Parts, x.Fixed = delta.Add, q.fixed
	return nil
}

// limits 已有名册只接受核准额度，旧制时仅按原实占的同一明确单位核算。
func (x *ExitSeats) limits(ctx context.Context, tx *ent.Tx, q *SeatOrder) ([]per.SeatLimit, error) {
	b := seatCatalog{tenant: q.Document.TenantID, places: map[seatPlace]string{}, quotas: map[string]seatPlace{}}
	if err := b.indexJobs(*q); err != nil {
		return nil, err
	}
	if err := b.load(ctx, tx); err != nil {
		return nil, err
	}
	if len(b.posts) != 0 || len(b.capacities) != 0 {
		return b.checkedLimits(q.Jobs)
	}
	return x.originalLimit(ctx, tx, q)
}

// originalLimit 兼容原件必须逐项匹配本人的单位、份额及主岗。
func (x *ExitSeats) originalLimit(ctx context.Context, tx *ent.Tx, q *SeatOrder) ([]per.SeatLimit, error) {
	// 已释放原实占和本次补回必须在同一天相接，不能因没有新版额度虚构容量。
	p, j := x.Prior, x.Job.Need
	if p == nil || p.TenantID != q.Document.TenantID || p.SegmentID == nil || p.SegmentNo != j.Job || p.QuotaKey != j.Quota || p.State != "RELEASED" ||
		p.ReleaseRef == nil || p.UnitKey == "" || p.ValidUntil == nil || p.ValidUntil.Format(time.DateOnly) != j.Period.From {
		return nil, orgfacts.ErrConflict
	}
	if x.Primary == nil || *p.SegmentID != x.Primary.ID || x.Primary.TenantID != p.TenantID {
		return nil, orgfacts.ErrConflict
	}
	a, err := perstore.LegacyExitSeat(ctx, tx, x.Primary, j.Period)
	if err != nil {
		return nil, err
	}
	// 不能使用字符串相似或同人其他岗位的旧单位。
	if !x.matchesPolicy(a) {
		return nil, orgfacts.ErrConflict
	}
	q.fixed = a.OriginalUnit()
	return []per.SeatLimit{{Quota: j.Quota, Period: j.Period, Limit: 1, Version: p.Version}}, nil
}

// matchesPolicy 原单位键、份额和岗位必须同时一致。
func (x *ExitSeats) matchesPolicy(a perstore.SeatProof) bool {
	p, j := x.Prior, x.Job.Need
	return a.OriginalUnit() == p.UnitKey && a.Company == x.Job.Company && a.Share == p.ShareKey && a.Share == x.Job.Share && a.Segment == j.Job && a.Quota == j.Quota && a.Amount == j.FTE
}

// Apply 只在同一事务实际批准后追加，历史已结束则直接记为追溯期间。
func (x *ExitSeats) Apply(ctx context.Context, tx *ent.Tx, at time.Time, history string) error {
	if x.Prior == nil || x.Prior.SegmentID == nil || len(x.Parts) == 0 {
		return orgfacts.ErrConflict
	}
	q := SeatOrder{Document: x.Document, Jobs: []SeatJob{x.Job}, fixed: x.Fixed}
	var rows []*ent.HcmPerSeatCreate
	for i, p := range x.Parts {
		row, err := q.createPart(tx, p, int32(i+1))
		if err != nil {
			return err
		}
		row.SetSegmentID(*x.Prior.SegmentID).SetState("USED")
		// 终止历史从未形成当前可用名额。
		if history != "" {
			row.SetState("RELEASED").SetReleaseRef(history).SetReleasedAt(at)
		}
		rows = append(rows, row)
	}
	return tx.HcmPerSeat.CreateBulk(rows...).Exec(ctx)
}
