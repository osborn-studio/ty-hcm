// 提前结束只改目标段与实占，保留自然止日、工作和其他任职。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

// persistEnd 生效时改写目标段、关闭依据并按计划退回实占。
func (v *termChange) persistEnd(log *changeBatch) error {
	plan := v.end.plan
	// 只有规则层明确允许生效时才改段、关依据并退额。
	if plan.Action != "APPLY" || plan.Period.Until == "" {
		return ErrConflict
	}
	end, err := time.Parse(time.DateOnly, plan.Period.Until)
	if err != nil {
		return ErrConflict
	}
	if err = v.closeEndSegment(end, log); err != nil {
		return err
	}
	// 依据按新终点关闭，再退该段尚未替代的实际占用。
	if err = v.closeEndBasis(end, log); err != nil {
		return err
	}
	if err = v.releaseEndSeats(end, log); err != nil {
		return err
	}
	// 段、依据、实占和审计变化随同一执行回执原子提交。
	return v.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(v.ctx)
}

// closeEndSegment 以原版本条件把自然止日提前到所选末日次日。
func (v *termChange) closeEndSegment(end time.Time, log *changeBatch) error {
	s := v.segment
	where := originalEnd(s.ValidUntil, hcmpersegment.ValidUntilIsNil, hcmpersegment.ValidUntil)
	err := v.Tx.HcmPerSegment.UpdateOne(s).Where(hcmpersegment.Version(s.Version), where).
		SetValidUntil(end).AddVersion(1).SetUpdatedAt(v.Now).Exec(v.ctx)
	if err != nil {
		return ErrConflict
	}
	log.closeRow("SEGMENT", s.ID, s.Version)
	return nil
}

// closeEndBasis 原依据止于新的段终点，已结束依据保持原期间。
func (v *termChange) closeEndBasis(end time.Time, log *changeBatch) error {
	rows, err := v.Tx.HcmPerBasis.Query().Where(hcmperbasis.TenantID(v.q.Tenant), hcmperbasis.SegmentID(v.segment.ID),
		hcmperbasis.ReplacedByIsNil(), hcmperbasis.Or(hcmperbasis.ValidUntilIsNil(), hcmperbasis.ValidUntilGT(end))).All(v.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err = v.Tx.HcmPerBasis.UpdateOne(row).Where(hcmperbasis.ID(row.ID), hcmperbasis.ReplacedByIsNil()).
			SetValidUntil(end).Exec(v.ctx); err != nil {
			return ErrConflict
		}
		log.closeRow("BASIS", row.ID, 1)
	}
	return nil
}

// releaseEndSeats 只按计划退回实占，支援没有独立席位。
func (v *termChange) releaseEndSeats(end time.Time, log *changeBatch) error {
	for _, part := range v.end.plan.Release {
		row, err := v.endSeat(part.Quota, part.Unit)
		if err != nil {
			return err
		}
		from, err := time.Parse(time.DateOnly, part.Period.From)
		if err != nil {
			return ErrConflict
		}
		if err = v.releaseEndSeat(row, from, log); err != nil {
			return err
		}
	}
	return nil
}

// endSeat 只接受本段未释放且尚未替代的实占片。
func (v *termChange) endSeat(quota string, slice int32) (seat *ent.HcmPerSeat, err error) {
	seat, err = v.Tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(v.q.Tenant), hcmperseat.SegmentID(v.segment.ID),
		hcmperseat.QuotaKey(quota), hcmperseat.SliceNo(slice), hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).Only(v.ctx)
	if err != nil {
		return nil, ErrConflict
	}
	return seat, nil
}

// releaseEndSeat 从计划首日起不再占用，原版本和释放依据同时留存。
func (v *termChange) releaseEndSeat(seat *ent.HcmPerSeat, from time.Time, log *changeBatch) error {
	err := v.Tx.HcmPerSeat.UpdateOne(seat).Where(hcmperseat.Version(seat.Version), hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).
		SetState("RELEASED").SetValidUntil(from).SetReleasedAt(v.Now).SetReleaseRef(v.revisionRef()).AddVersion(1).SetUpdatedAt(v.Now).Exec(v.ctx)
	if err != nil {
		return ErrConflict
	}
	log.closeRow("SEAT", seat.ID, seat.Version)
	return nil
}
