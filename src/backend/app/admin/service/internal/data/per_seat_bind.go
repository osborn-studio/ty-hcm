// 已持有原批准和最终执行指令时，只将完全覆盖同一任职段的预留直接转实。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// BindSeats 是同一事务内的单段子步骤。需重切、替代或跨修订接续的由上层另办。
func (d SeatDocument) BindSeats(ctx context.Context, tx *ent.Tx, segmentID int64) error {
	if err := lockStaffTenant(ctx, tx, d.TenantID); err != nil {
		return err
	}
	if _, err := d.lock(ctx, tx); err != nil {
		return err
	}
	// 从真实当前段还原日期与批准凭据，忽略任何客户端声明。
	s, err := tx.HcmPerSegment.Query().Where(hcmpersegment.TenantID(d.TenantID), hcmpersegment.OriginBookID(d.BookID),
		hcmpersegment.RevisionID(d.RevisionID), hcmpersegment.ID(segmentID), hcmpersegment.ReplacedByIsNil(),
		hcmpersegment.SeatExempt(false), hcmpersegment.KindIn("PRIMARY", "PART_TIME")).ForUpdate().Only(ctx)
	if err != nil {
		return seatReadError(err)
	}
	return d.bindSegment(ctx, tx, s)
}

// bindSegment 依主键顺序读取同一真实段所对应的全部切片。
func (d SeatDocument) bindSegment(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSegment) error {
	rows, err := tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(d.TenantID), hcmperseat.OriginBookID(d.BookID),
		hcmperseat.RevisionID(d.RevisionID), hcmperseat.SegmentNo(s.SegmentNo), hcmperseat.SupersededByIsNil()).
		Order(ent.Asc(hcmperseat.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	return bindSeatRows(ctx, tx, s, rows)
}

// bindSeatRows 只允许全部初次转实或全部已转实的重放，不补一半。
func bindSeatRows(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSegment, rows []*ent.HcmPerSeat) error {
	if !wholeSegment(s, rows) {
		return orgfacts.ErrConflict
	}
	held, err := perstore.SeatReturns(s.TenantID, s.RevisionID, rows)
	if err != nil || len(held) == 0 {
		return err
	}
	if len(held) != len(rows) {
		return orgfacts.ErrConflict
	}
	// 版本条件和命中数量共同核实整段结果。
	n, err := heldUpdate(tx, s.TenantID, s.RevisionID, held).SetState("USED").SetSegmentID(s.ID).Save(ctx)
	if err == nil && n != len(held) {
		return orgfacts.ErrConflict
	}
	return err
}

// wholeSegment 由数据库排他保证片间不交叠，这里核首尾、全覆盖和每片的稳定归属。
func wholeSegment(s *ent.HcmPerSegment, rows []*ent.HcmPerSeat) bool {
	span := seatDates(s.ValidFrom, s.ValidUntil)
	periods := make([]orgfacts.Period, 0, len(rows))
	for _, r := range rows {
		if r.State != "HELD" && (r.State != "USED" || r.SegmentID == nil || *r.SegmentID != s.ID) {
			return false
		}
		if r.QuotaKey != s.QuotaKey || r.OccupancyKey != s.OccupancyKey || r.ShareKey != s.ShareKey || r.Amount != "1" {
			return false
		}
		// 不能用跨界片或缺日片凑整段。
		p := seatDates(r.ValidFrom, r.ValidUntil)
		if !seatCovers(span, p) {
			return false
		}
		periods = append(periods, p)
	}
	return seatCovered(periods, span)
}
