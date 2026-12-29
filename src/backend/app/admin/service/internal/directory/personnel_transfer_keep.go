// 同公司同店原岗换组时沿用已核准的席位，只有生效才切换任职段。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// keepOriginalUnits 原段及各片已经通过完整覆盖校验，仅把切换日及其后的行交给整单试算。
func (x *transferChange) keepOriginalUnits() error {
	x.continued = nil
	d, s := x.proof.Target, x.seat
	old := x.observedPost(x.segment, x.original)
	next := MovePost{Company: d.Company, Store: d.Store, Position: d.Position, Exempt: d.SeatExempt}
	if !old.sameOccupiedPost(next) {
		return nil
	}
	if old.Quota != s.Quota || old.Share != s.Share || old.FTE != s.Amount {
		return roles.ErrConflict
	}
	// 不能把已经结束的片重复作为本次沿用依据。
	for _, r := range x.original {
		if r.ValidUntil == nil || r.ValidUntil.After(x.q.Day) {
			x.continued = append(x.continued, r)
		}
	}
	if len(x.continued) == 0 {
		return roles.ErrConflict
	}
	return nil
}

// continueOriginalUnits 原片截止后在同笔事务中接续原单位，不按空余顺序重新选号。
func (x *entryChanges) continueOriginalUnits(segment int64) error {
	r := x.rows
	if err := x.continueUnits(x.continued, seatContinuation{r.Day, r.Segment, r.Occupancy}); err != nil {
		return err
	}
	return x.bindReserved(segment)
}

// seatContinuation 同一席位从实际变更首日起接续，不能重新择号。
type seatContinuation struct {
	Day       time.Time // 接续首日
	Segment   string    // 新主岗段
	Occupancy string    // 核准占用依据
}

// continueUnits 用工类型换组与同岗调动共用原席位的单位、份额和真实终日。
func (x *approvalTicket) continueUnits(held []*ent.HcmPerSeat, r seatContinuation) error {
	d := x.seatDocument()
	rows := make([]*ent.HcmPerSeatCreate, 0, len(held))
	for i, old := range held {
		start := old.ValidFrom
		if start.Before(r.Day) {
			start = r.Day
		}
		row := x.Tx.HcmPerSeat.Create().SetTenantID(d.TenantID).SetOriginBookID(d.BookID).SetRevisionID(d.RevisionID).
			SetSegmentNo(r.Segment).SetSliceNo(int32(i + 1)).SetQuotaKey(old.QuotaKey).SetUnitKey(old.UnitKey).
			SetShareKey(old.ShareKey).SetOccupancyKey(r.Occupancy).SetAmount(old.Amount).SetState("HELD").
			SetValidFrom(start).SetNillableValidUntil(old.ValidUntil)
		rows = append(rows, row)
	}
	// 仅物化已复核的沿用片，绑定及记账仍走整单转实。
	if err := x.Tx.HcmPerSeat.CreateBulk(rows...).Exec(x.ctx); err != nil {
		return seatError(err)
	}
	return nil
}
