// 登记实占之前核验同一企业中与开放任职期相交的所有占用。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/per"
)

// reserveUnit 对应数据库单位排他区间，历史释放的实占也不能抹去。
func (x *localEntry) reserveUnit() error {
	a, r := x.seat, x.rows
	query := x.Tx.HcmPerSeat.Query()
	if r.Until != nil {
		query.Where(s.ValidFromLT(*r.Until))
	}
	seat, err := query.Where(s.TenantID(r.Tenant), s.QuotaKey(a.Quota), s.UnitKey(a.Unit),
		s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(r.Day)), s.Or(s.StateIn("HELD", "USED"), s.SegmentIDNotNil())).ForUpdate().Only(x.ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	return x.validateReservation(seat)
}

// validateReservation 来源占用键及修订都要相同，旧单位不能被重新绑定。
func (x *localEntry) validateReservation(seat *ent.HcmPerSeat) error {
	a, r := x.seat, x.rows
	req := per.OnboardSeat{Unit: a.Unit, Source: r.Occupancy, Segment: r.Segment, Revision: r.Revision}
	var existing per.OnboardSeat
	state := ""
	if seat != nil {
		// 预约与本次生效所用的期间须一致。
		if !x.sameSeat(seat) {
			return ErrConflict
		}
		existing = per.OnboardSeat{Unit: seat.UnitKey, Source: seat.OccupancyKey, Segment: seat.SegmentNo, Revision: seat.RevisionID}
		state = seat.State
	}
	return x.chooseSeat(req, existing, seat, state)
}

// sameSeat 同期、同账套和同一批准份额缺一不可。
func (x *localEntry) sameSeat(seat *ent.HcmPerSeat) bool {
	r := x.rows
	return seat.OriginBookID == r.Book && seat.ShareKey == r.Share && seat.Amount == r.FTE && seat.ValidFrom.Equal(r.Day) && (seat.ValidUntil == nil && r.Until == nil || seat.ValidUntil != nil && r.Until != nil && seat.ValidUntil.Equal(*r.Until))
}

// chooseSeat 已转实的指令只能由原命令回读，不能在新的处理事务重写。
func (x *localEntry) chooseSeat(req, existing per.OnboardSeat, seat *ent.HcmPerSeat, state string) error {
	action, err := req.Transition(existing, state, *x.seat.Reserve)
	if err != nil || action == "REPLAY" {
		return ErrConflict
	}
	x.held = seat
	return nil
}

// occupy 预占转实只更新当前行，无预占的批准件才允许新建。
func (x *localEntry) occupy(segment int64) (*ent.HcmPerSeat, error) {
	r := x.rows
	if x.held != nil {
		return x.Tx.HcmPerSeat.UpdateOne(x.held).Where(s.State("HELD"), s.Version(x.held.Version)).
			SetSegmentID(segment).SetState("USED").AddVersion(1).SetUpdatedAt(x.Now).Save(x.ctx)
	}
	return x.Tx.HcmPerSeat.Create().SetTenantID(r.Tenant).SetOriginBookID(r.Book).SetRevisionID(r.Revision).SetSegmentNo(r.Segment).
		SetValidFrom(r.Day).SetNillableValidUntil(r.Until).SetQuotaKey(r.Quota).SetUnitKey(x.seat.Unit).SetOccupancyKey(r.Occupancy).SetShareKey(r.Share).SetAmount(r.FTE).
		SetState("USED").SetSegmentID(segment).Save(x.ctx)
}
