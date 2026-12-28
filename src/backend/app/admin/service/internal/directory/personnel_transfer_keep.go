// 同公司同店原岗换组时沿用已核准的席位，只有生效才切换任职段。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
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
	d, r := x.seatDocument(), x.rows
	rows := make([]*ent.HcmPerSeatCreate, 0, len(x.continued))
	for i, old := range x.continued {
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
	return x.bindReserved(segment)
}
