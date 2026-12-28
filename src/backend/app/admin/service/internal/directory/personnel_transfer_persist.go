// 调动旧段、占用、接收责任与两侧变更一并提交。
package directory

import (
	"fmt"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// persist 调出和接收任意一步失败均回滚到原未生效状态。
func (x *transferChange) persist(log *changeBatch) error {
	if x.next == nil {
		return ErrConflict
	}
	if err := x.closeOriginal(log); err != nil {
		return err
	}
	if err := x.closeParts(log); err != nil {
		return err
	}
	// 原侧已经关闭，后面的接收步骤与之共用一次提交。
	x.next.rows.EventID = log.event
	changes := entryChanges{localEntry: x.next, changeBatch: log}
	segment, err := x.receiveSegment(&changes)
	if err != nil {
		return err
	}
	// 接收方必须有核准的实占或免占依据以及相应责任。
	if err = x.writeGroup(log, segment); err != nil {
		return err
	}
	return changes.acceptTransfer(segment)
}

// closeParts 兼岗与原工作同笔截止，不修改已结束任职或免占段的席位。
func (x *transferChange) closeParts(log *changeBatch) error {
	if len(x.parts) == 0 {
		return nil
	}
	facts, seats, keys := []*ent.HcmPerBasis{}, []*ent.HcmPerSeat{}, []predicate.HcmPerSegment{}
	for _, p := range x.parts {
		s := p.Post
		end := originalEnd(s.ValidUntil, hcmpersegment.ValidUntilIsNil, hcmpersegment.ValidUntil)
		keys = append(keys, hcmpersegment.And(hcmpersegment.ID(s.ID), hcmpersegment.Version(s.Version), end))
		log.closeRow("SEGMENT", s.ID, s.Version)
		facts = append(facts, p.Basis...)
		seats = append(seats, p.Seats...)
	}
	// 每类数据批量提交，任一步失败由外层撤回。
	if err := x.endPartRows(keys); err != nil {
		return err
	}
	if err := x.endBasis(log, facts); err != nil {
		return err
	}
	return x.releaseRows(log, seats)
}

// endPartRows 严格限定原雇佣、任职类别和所有段的原版本。
func (x *transferChange) endPartRows(keys []predicate.HcmPerSegment) error {
	n, err := x.Tx.HcmPerSegment.Update().Where(hcmpersegment.TenantID(x.q.Tenant), hcmpersegment.EmploymentID(x.job.ID), hcmpersegment.Kind("PART_TIME"),
		hcmpersegment.ReplacedByIsNil(), hcmpersegment.Or(keys...)).SetValidUntil(x.q.Day).AddVersion(1).SetUpdatedAt(x.Now).Save(x.ctx)
	if err == nil && n != len(keys) {
		return ErrConflict
	}
	return err
}

// closeOriginal 持锁且带版本关闭原任职，同时截止该段全部已核准依据。
func (x *transferChange) closeOriginal(log *changeBatch) error {
	s := x.segment
	end := originalEnd(s.ValidUntil, hcmpersegment.ValidUntilIsNil, hcmpersegment.ValidUntil)
	err := x.Tx.HcmPerSegment.UpdateOne(s).Where(hcmpersegment.Version(s.Version), end).
		SetValidUntil(x.q.Day).AddVersion(1).SetUpdatedAt(x.Now).Exec(x.ctx)
	if err != nil {
		return err
	}
	log.closeRow("SEGMENT", s.ID, s.Version)
	if err = x.closeBasis(log); err != nil {
		return err
	}
	return x.releaseOriginal(log)
}

// releaseOriginal 原实占保留期间和实际释放依据。
func (x *transferChange) releaseOriginal(log *changeBatch) error {
	if x.segment.SeatExempt && x.proof.Target != nil && len(x.original) == 0 {
		return nil
	}
	if len(x.original) == 0 {
		return ErrConflict
	}
	return x.releaseRows(log, x.original)
}

// releaseRows 只处理交接日及以后的占用，已结束片保留原期间和版本。
func (x *transferChange) releaseRows(log *changeBatch, rows []*ent.HcmPerSeat) error {
	var future, cut []*ent.HcmPerSeat
	for _, r := range rows {
		if !r.ValidFrom.Before(x.q.Day) {
			future = append(future, r)
		} else if r.ValidUntil == nil || r.ValidUntil.After(x.q.Day) {
			cut = append(cut, r)
		}
	}
	if err := x.closeSeats(log, future, false); err != nil {
		return err
	}
	return x.closeSeats(log, cut, true)
}

// closeSeats 按已锁定的原片与版本分两批提交，禁止逐片改起日。
func (x *transferChange) closeSeats(log *changeBatch, rows []*ent.HcmPerSeat, cut bool) error {
	if len(rows) == 0 {
		return nil
	}
	keys := make([]predicate.HcmPerSeat, 0, len(rows))
	for _, old := range rows {
		end := originalEnd(old.ValidUntil, hcmperseat.ValidUntilIsNil, hcmperseat.ValidUntil)
		keys = append(keys, hcmperseat.And(hcmperseat.ID(old.ID), hcmperseat.SegmentID(*old.SegmentID), hcmperseat.Version(old.Version), end))
		log.closeRow("SEAT", old.ID, old.Version)
	}
	// 任一片版本或终点变化都应撤回整笔交接。
	u := x.Tx.HcmPerSeat.Update().Where(hcmperseat.TenantID(x.q.Tenant), hcmperseat.Or(keys...),
		hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).SetState("RELEASED").AddVersion(1).SetUpdatedAt(x.Now).SetReleasedAt(x.Now).SetReleaseRef(x.revisionRef())
	x.seatCutoff(u, cut)
	n, err := u.Save(x.ctx)
	if err == nil && n != len(keys) {
		return ErrConflict
	}
	return err
}

// seatCutoff 跨日片止于交接日，尚未启用的整片止于各自起日，保留核准记录。
func (x *transferChange) seatCutoff(u *ent.HcmPerSeatUpdate, cut bool) {
	if cut {
		u.SetValidUntil(x.q.Day)
		return
	}
	u.Modify(func(q *sql.UpdateBuilder) {
		q.Set(hcmperseat.FieldValidUntil, sql.Expr(hcmperseat.FieldValidFrom))
	})
}

// closeBasis 只关闭已核对的原段，逐行记录变化但批量落库。
func (x *transferChange) closeBasis(log *changeBatch) error {
	return x.endBasis(log, x.basis)
}

// endBasis 主职及兼岗都按锁内已核对的版本标识和原终点更新。
func (x *transferChange) endBasis(log *changeBatch, rows []*ent.HcmPerBasis) error {
	keys := make([]predicate.HcmPerBasis, 0, len(rows))
	for _, b := range rows {
		end := originalEnd(b.ValidUntil, hcmperbasis.ValidUntilIsNil, hcmperbasis.ValidUntil)
		keys = append(keys, hcmperbasis.And(hcmperbasis.ID(b.ID), end))
		log.closeRow("BASIS", b.ID, 1)
	}
	n, err := x.Tx.HcmPerBasis.Update().Where(hcmperbasis.TenantID(x.q.Tenant), hcmperbasis.Or(keys...), hcmperbasis.ReplacedByIsNil()).
		SetValidUntil(x.q.Day).Save(x.ctx)
	if err == nil && n != len(keys) {
		return ErrConflict
	}
	return err
}

// closeRow 留存变化前后版本，原始受理行不被覆盖。
func (b *changeBatch) closeRow(kind string, id, version int64) {
	b.add(kind, id, version+1).SetBeforeRef(fmt.Sprintf("%s:%d:%d", kind, id, version))
}

// acceptTransfer 接收段只利用同一申请的预留，绝不重新占用原店名额。
func (x *entryChanges) acceptTransfer(segment int64) error {
	if err := x.occupy(segment); err != nil {
		return err
	}
	if err := x.writeBasis(segment); err != nil {
		return err
	}
	// 实际预占转为实占时保留原版本。
	x.add("SEGMENT", segment, 1)
	return x.Tx.HcmPerChange.CreateBulk(x.changes...).Exec(x.ctx)
}
