// 核算同时保留当初的占编申请和后来独立核准的整段免占结论。
package directory

import (
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// loadReturns 只有已变版的免占兼岗才需要查替代原件；缺证时仍严格核对原批准正文。
func (d *payrollData) loadReturns() error {
	var ids []int64
	for _, s := range d.segments {
		if s.Kind == "PART_TIME" && s.SeatExempt && s.Version > 1 && s.ValidUntil != nil {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// 每个核算批次只批量读取一次历史，不在日片循环中访问数据库。
	b := d.batch
	rows, err := b.Tx.HcmPerSeat.Query().Where(u.TenantID(b.access.q.Tenant), u.SegmentIDIn(ids...), u.SupersededByNotNil(), u.State("USED"), approvedReturn).
		Order(ent.Asc(u.FieldValidFrom, u.FieldID)).All(b.ctx)
	if err != nil {
		return err
	}
	// 多片必须出自同一批准且恰好覆盖整段。
	d.indexReturns(rows)
	return nil
}

// approvedReturn 与重装共用逐项校验，不能以其他更正或仅有免占标记代替本单。
func approvedReturn(q *sql.Selector) {
	q.Where(sql.ExprP(`EXISTS (SELECT FROM hcm_per_evidence e
 JOIN hcm_revision r ON (r.tenant_id,r.book_id,r.id)=(e.tenant_id,e.book_id,e.revision_id)
 WHERE (e.tenant_id,e.book_id,e.revision_id)=(hcm_per_seat.tenant_id,hcm_per_seat.origin_book_id,hcm_per_seat.superseded_by)
 AND e.event_key='SEAT_REPLACE' AND e.edition=1 AND r.approval_state='APPROVED'
 AND e.basis=r.snapshot->'seatReplacements' AND per_relation_return(hcm_per_seat,e))`))
}

// indexReturns 按各片的原占用期间核对连续性，不允许以局部退占解释整段免占。
func (d *payrollData) indexReturns(rows []*ent.HcmPerSeat) {
	parts := map[int64][]*ent.HcmPerSeat{}
	for _, r := range rows {
		parts[*r.SegmentID] = append(parts[*r.SegmentID], r)
	}
	d.returns = map[int64]int64{}
	for _, s := range d.segments {
		if rev := coveredReturn(s, parts[s.ID]); rev > 0 {
			d.returns[s.ID] = rev
		}
	}
}

// coveredReturn 每个连续原片必须归属于同一张退占单，日期从起点覆盖到排他止日。
func coveredReturn(s *ent.HcmPerSegment, pieces []*ent.HcmPerSeat) int64 {
	if len(pieces) == 0 || s.ValidUntil == nil {
		return 0
	}
	rev, next := *pieces[0].SupersededBy, s.ValidFrom
	for _, p := range pieces {
		if *p.SupersededBy != rev || !p.ValidFrom.Equal(next) || p.ValidUntil == nil {
			return 0
		}
		next = *p.ValidUntil
	}
	if !next.Equal(*s.ValidUntil) {
		return 0
	}
	return rev
}

// originalAssignment 原依据按当时的实占核验，当前免占修订单独核对并计入本片摘要。
func (c *payrollSlice) originalAssignment() *ent.HcmPerSegment {
	s := c.subject.segment
	revision := c.data.returns[s.ID]
	if revision == 0 {
		return s
	}
	c.checkSource(revision, s.OriginBookID)
	c.proof("relationReturn", revision, s.ID, s.ExemptRef, c.part)
	original := *s
	original.SeatExempt, original.ExemptRef = false, nil
	return &original
}
