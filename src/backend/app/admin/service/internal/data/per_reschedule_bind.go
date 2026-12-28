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
	// 每一片必须仍在本次核定的修订与版本。
	keys := make([]predicate.HcmPerSeat, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, s.And(s.ID(row.ID), s.RevisionID(row.RevisionID), s.Version(row.Version)))
	}
	count, err := tx.HcmPerSeat.Update().Where(s.TenantID(q.TenantID), s.Or(keys...), s.State("HELD"), s.SegmentIDIsNil(),
		s.SupersededByIsNil()).SetState("USED").SetSegmentID(id).AddVersion(1).Save(ctx)
	if err == nil && count != len(rows) {
		return nil, orgfacts.ErrConflict
	}
	return rows, err
}
