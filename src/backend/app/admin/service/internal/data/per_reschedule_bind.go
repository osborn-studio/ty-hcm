// 已落实改期的差额仍属各自修订，执行时以同一段号联合复查与转实。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// dateSeats 锁定本原单、历次已落实改期的未转实片，排除其他根和退回修订。
func (q SeatDocument) dateSeats(ctx context.Context, tx *ent.Tx, segment string) ([]*ent.HcmPerSeat, error) {
	var ids []int64
	err := tx.HcmPerDocket.Query().Where(d.TenantID(q.TenantID), d.BookID(q.BookID), d.RootCaseID(q.CaseID),
		d.Kind("ENTRY_DATE"), d.Stage("APPLIED"), d.ParentRevisionID(q.RevisionID)).Select(d.FieldRevisionID).Scan(ctx, &ids)
	if err != nil {
		return nil, err
	}
	ids = append(ids, q.RevisionID)
	return tx.HcmPerSeat.Query().Where(s.TenantID(q.TenantID), s.OriginBookID(q.BookID), s.RevisionIDIn(ids...), s.SegmentNo(segment),
		s.SupersededByIsNil(), s.State("HELD"), s.SegmentIDIsNil()).Order(ent.Asc(s.FieldID)).ForUpdate().All(ctx)
}

// ReviewDateSeats 用当前代的覆盖期间与已核准差额复用原占位算法。
func (q SeatOrder) ReviewDateSeats(ctx context.Context, tx *ent.Tx, day time.Time) error {
	rows, err := q.Document.dateSeats(ctx, tx, q.Jobs[0].Need.Job)
	if err != nil {
		return err
	}
	if err = q.dateSource(ctx, tx, rows); err != nil {
		return err
	}
	q.Jobs[0].Need.Period.From = day.Format(time.DateOnly)
	for _, row := range rows {
		if row.RevisionID != q.Document.RevisionID {
			q.Carry = append(q.Carry, perstore.SeatReturn{ID: row.ID, Version: row.Version})
		}
	}
	return q.ReviewSeats(ctx, tx, true)
}

// BindDateSeats 只允许真实任职段与全部已锁定的预留片一同转实。
func (q SeatDocument) BindDateSeats(ctx context.Context, tx *ent.Tx, id int64) ([]*ent.HcmPerSeat, error) {
	seg, err := tx.HcmPerSegment.Query().Where(g.TenantID(q.TenantID), g.OriginBookID(q.BookID), g.ID(id), g.RevisionID(q.RevisionID),
		g.ReplacedByIsNil(), g.SeatExempt(false), g.Kind("PRIMARY")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, seatReadError(err)
	}
	rows, err := q.dateSeats(ctx, tx, seg.SegmentNo)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || !wholeSegment(seg, rows) {
		return nil, orgfacts.ErrConflict
	}
	return rows, q.useDateSeats(ctx, tx, rows, id)
}

// dateUpdate 每一片必须仍在本次核定的修订与版本。
func (q SeatDocument) dateUpdate(tx *ent.Tx, rows []*ent.HcmPerSeat) *ent.HcmPerSeatUpdate {
	keys := make([]predicate.HcmPerSeat, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, s.And(s.ID(row.ID), s.RevisionID(row.RevisionID), s.Version(row.Version)))
	}
	return tx.HcmPerSeat.Update().Where(s.TenantID(q.TenantID), s.Or(keys...), s.State("HELD"), s.SegmentIDIsNil(),
		s.SupersededByIsNil()).AddVersion(1)
}

// useDateSeats 整组转实，少一片也回滚。
func (q SeatDocument) useDateSeats(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSeat, id int64) error {
	count, err := q.dateUpdate(tx, rows).SetState("USED").SetSegmentID(id).Save(ctx)
	if err == nil && count != len(rows) {
		return orgfacts.ErrConflict
	}
	return err
}

// dateSource 推迟可能使原预留全部释放，以最后仍有效的片所属修订做原样复核。
func (q *SeatOrder) dateSource(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSeat) error {
	if len(rows) == 0 {
		return orgfacts.ErrConflict
	}
	source := rows[0].RevisionID
	if source == q.Document.RevisionID {
		return nil
	}
	doc := q.Document
	owner, err := tx.HcmPerDocket.Query().Where(d.TenantID(doc.TenantID), d.BookID(doc.BookID), d.RootCaseID(doc.CaseID), d.ParentRevisionID(doc.RevisionID), d.RevisionID(source), d.Kind("ENTRY_DATE"), d.Stage("APPLIED")).Only(ctx)
	if err != nil {
		return seatReadError(err)
	}
	q.Document.CaseID, q.Document.RevisionID = owner.CaseID, source
	return nil
}

// DateSeatCut 原单先前生效的占位从新业务日起继续，不动原预留工号。
type DateSeatCut struct {
	Segment  string    // 原段
	Day      time.Time // 新业务日
	Revision int64     // 已批准的改期
	Proof    string    // 本次批准摘要
	At       time.Time // 办理时刻
}

// DelaySeats 推迟不会新增容量，只有跨界的片保留原单位和剩余期间。
func (q SeatDocument) DelaySeats(ctx context.Context, tx *ent.Tx, c DateSeatCut) error {
	rows, err := q.dateSeats(ctx, tx, c.Segment)
	if err != nil {
		return err
	}
	old, tail, err := c.before(rows)
	if err != nil {
		return err
	}
	if err = c.cut(ctx, q.dateUpdate(tx, old), len(old)); err != nil || tail == nil {
		return err
	}
	return c.resume(ctx, tx, tail)
}

// before 标记原段中需要释放的预留以及保留尾段的唯一依据。
func (c DateSeatCut) before(rows []*ent.HcmPerSeat) ([]*ent.HcmPerSeat, *ent.HcmPerSeat, error) {
	var old []*ent.HcmPerSeat
	var tail *ent.HcmPerSeat
	for _, r := range rows {
		if !r.ValidFrom.Before(c.Day) {
			continue
		}
		old = append(old, r)
		// 合法的同一主岗最多有一片跨过新起日。
		if r.ValidUntil == nil || r.ValidUntil.After(c.Day) {
			if tail != nil {
				return nil, nil, orgfacts.ErrConflict
			}
			tail = r
		}
	}
	if len(old) == 0 {
		return nil, nil, orgfacts.ErrConflict
	}
	return old, tail, nil
}

// cut 先关闭原预留再由本次修订接续，更新和补片同事务成功。
func (c DateSeatCut) cut(ctx context.Context, u *ent.HcmPerSeatUpdate, n int) error {
	count, err := u.SetState("RELEASED").SetReleaseRef(c.Proof).SetReleasedAt(c.At).Save(ctx)
	if err != nil {
		return err
	}
	if count != n {
		return orgfacts.ErrConflict
	}
	return nil
}

// resume 原片的单位、占量和止日全部沿用。
func (c DateSeatCut) resume(ctx context.Context, tx *ent.Tx, r *ent.HcmPerSeat) error {
	return tx.HcmPerSeat.Create().SetTenantID(r.TenantID).SetOriginBookID(r.OriginBookID).SetRevisionID(c.Revision).
		SetSegmentNo(r.SegmentNo).SetSliceNo(1).SetQuotaKey(r.QuotaKey).SetUnitKey(r.UnitKey).
		SetShareKey(r.ShareKey).SetOccupancyKey(r.OccupancyKey).SetAmount(r.Amount).SetState("HELD").
		SetValidFrom(c.Day).SetNillableValidUntil(r.ValidUntil).Exec(ctx)
}
