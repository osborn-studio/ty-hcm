// 同一工作转全职可同时补多个原段。只在调用方已经锁定的事务内整批核销。
package data

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// BindRelation 同时处理本次切出的新段和整段转占的原兼岗，不改原已占用行。
func (d SeatDocument) BindRelation(ctx context.Context, tx *ent.Tx, job int64, numbers []string) ([]perstore.SeatReturn, error) {
	if _, err := d.lock(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := tx.HcmPerSeat.Query().Where(u.TenantID(d.TenantID), u.OriginBookID(d.BookID), u.RevisionID(d.RevisionID), u.SupersededByIsNil()).
		Order(ent.Asc(u.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(numbers) == 0 && len(rows) == 0 {
		return nil, nil
	}
	// 核对每个接收段的真实主键和完整期间，不按请求提供的顺序绑定。
	posts, err := tx.HcmPerSegment.Query().Where(s.TenantID(d.TenantID), s.OriginBookID(d.BookID), s.EmploymentID(job), s.SegmentNoIn(numbers...),
		s.KindIn("PRIMARY", "PART_TIME"), s.SeatExempt(false), s.ReplacedByIsNil()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(posts) != len(numbers) || !allRelationSeats(posts, rows) {
		return nil, orgfacts.ErrConflict
	}
	return d.consumeRelation(ctx, tx, rows)
}

// consumeRelation 原单全部席位都须仍处于可转实状态。
func (d SeatDocument) consumeRelation(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSeat) ([]perstore.SeatReturn, error) {
	held, err := perstore.SeatReturns(d.TenantID, d.RevisionID, rows)
	if err != nil || len(held) != len(rows) {
		return nil, orgfacts.ErrConflict
	}
	return held, d.bindChanges(ctx, tx, held)
}

// allRelationSeats 每片必须有唯一接收段，每段占用精确覆盖核准期间。
func allRelationSeats(posts []*ent.HcmPerSegment, rows []*ent.HcmPerSeat) bool {
	groups := map[string][]*ent.HcmPerSeat{}
	for _, r := range rows {
		groups[r.SegmentNo] = append(groups[r.SegmentNo], r)
	}
	if len(groups) != len(posts) {
		return false
	}
	for _, p := range posts {
		if !wholeSegment(p, groups[p.SegmentNo]) {
			return false
		}
	}
	return true
}

// bindChanges 同一事务内以稳定段号关联主键，版本不符或缺任一片均让整单回滚。
func (d SeatDocument) bindChanges(ctx context.Context, tx *ent.Tx, held []perstore.SeatReturn) error {
	n, err := heldUpdate(tx, d.TenantID, d.RevisionID, held).SetState("USED").Modify(func(update *sql.UpdateBuilder) {
		row := sql.Table(s.Table)
		id := sql.Select(row.C(s.FieldID)).From(row).Where(sql.And(sql.EQ(row.C(s.FieldTenantID), d.TenantID),
			sql.ColumnsEQ(row.C(s.FieldSegmentNo), sql.Table(u.Table).C(u.FieldSegmentNo))))
		update.Set(u.FieldSegmentID, sql.ExprFunc(func(b *sql.Builder) { b.WriteString("(").Join(id).WriteString(")") }))
	}).Save(ctx)
	if err == nil && n != len(held) {
		return orgfacts.ErrConflict
	}
	return err
}
