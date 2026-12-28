// 送审、到岗、调入、兼职均按同一修订和全部核准期间处理预占。
package directory

import (
	"errors"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// seatDocument 企业、账套及当前修订始终取自原件。
func (t *approvalTicket) seatDocument() data.SeatDocument {
	r := t.row
	return data.SeatDocument{TenantID: r.TenantID, BookID: r.BookID, CaseID: r.CaseID, RevisionID: r.ID}
}

// seatOrder 目标公司和门店按受理时核准的接收段取值，支援沿用派出段。
func (t *approvalTicket) seatOrder() (data.SeatOrder, error) {
	if t.relation != nil {
		return t.relation.order, nil
	}
	return t.singleSeatOrder()
}

// singleSeatOrder 兼岗、调动和入职每次只新增一段。
func (t *approvalTicket) singleSeatOrder() (data.SeatOrder, error) {
	s := t.seat
	// 调入门店不合法时仅在无固定单位时拒绝。
	id, err := per.PlatformID(s.Store)
	if err != nil && s.OriginalUnit() == "" {
		return data.SeatOrder{}, ErrConflict
	}
	// 岗位需求按原到岗日和冻结期间组装。
	need, err := t.rosterNeed(s)
	if err != nil {
		return data.SeatOrder{}, err
	}
	return t.seatDateOrder(t.seatJob(need, int64(id))), nil
}

// rosterNeed 原或改期单都从同一冻结到岗日计算岗位需求，不改原段号。
func (t *approvalTicket) rosterNeed(s perstore.SeatProof) (per.SeatNeed, error) {
	end, err := t.holdUntil()
	if err != nil {
		return per.SeatNeed{}, err
	}
	day, err := time.Parse(time.DateOnly, s.Arrival)
	if err != nil {
		return per.SeatNeed{}, ErrConflict
	}
	need := per.SeatNeed{Job: s.Segment, Kind: "PRIMARY", Quota: s.Quota, Period: rosterSpan(day, end), FTE: s.Amount}
	// 兼岗可以没有结束日，类别始终由原申请决定。
	if t.body.Term != nil && t.body.Term.Axis == "PART_TIME" {
		need.Kind = "PART_TIME"
	}
	return need, nil
}

// seatDateOrder 改期子单只把新增日期段按独立段号送入正式分配。
func (t *approvalTicket) seatDateOrder(order data.SeatOrder) data.SeatOrder {
	// 非改期子单保持原岗位和原修订。
	if !t.dateChild() {
		return order
	}
	// 早到只占新增的 [新日, 原日) 段。
	extra, ok := (data.DateSpan{Original: t.seat.Arrival, Next: t.body.Data.GetArrivalDate()}).Additions()
	if !ok {
		return order
	}
	return dateSeatOrder(order, extra, t.row.ID)
}

// dateChild 只有关联改期子单走差额占位，原单保持原规则。
func (t *approvalTicket) dateChild() bool {
	return t.owners != nil && t.owners.docket.Kind == "ENTRY_DATE"
}

// seatJob 调入使用接收岗位和单位，其他业务沿用本人岗位依据。
func (t *approvalTicket) seatJob(need per.SeatNeed, id int64) data.SeatOrder {
	s := t.seat
	j := data.SeatJob{Need: need, Company: s.Company, OrgID: id, Share: s.Share, Position: t.body.Data.GetPositionKey(), Occupancy: t.body.Data.GetOccupancyKey()}
	if s.ExemptOffer > 0 {
		j.Need.Exempt, j.Need.Labor, j.Need.Reason = true, t.body.Data.GetRelation() == "LABOR", fmt.Sprint(s.ExemptOffer)
	}
	if p := t.body.Term; p != nil && p.Target != nil {
		j.Position, j.Occupancy = p.Target.Position, p.Target.Occupancy
		if p.Target.SeatExempt && p.Target.ExemptRef != nil {
			j.Need.Exempt, j.Need.Labor, j.Need.Reason = true, p.Target.Relation == "LABOR", fmt.Sprint(*p.Target.ExemptRef)
		}
	}
	// 同岗换组只核原实占，其余业务按接收任职号独立登记。
	q := data.SeatOrder{Document: t.seatDocument(), Jobs: []data.SeatJob{j}, Original: s}
	for _, r := range t.continued {
		q.Jobs[0].Need.Job = r.SegmentNo
		q.Carry = append(q.Carry, perstore.SeatReturn{ID: r.ID, Version: r.Version})
	}
	return q
}

// reserveSeats 原件经办仍由公共审批检查，名额只走整单预留。
func (t *approvalTicket) reserveSeats(number *data.NumberRequest) error {
	q, err := t.seatOrder()
	if err != nil {
		return err
	}
	q.Number = number
	result, err := q.Reserve(t.ctx, t.Tx)
	// 变更用工类型允许同单有多种占免方向，须与锁内逐岗计划完全一致。
	if err == nil && t.relation != nil {
		return t.relation.matchDelta(result.Seats)
	}
	if err == nil && len(q.Carry) > 0 && (len(result.Seats.Add) != 0 || len(result.Seats.Release) != 0 || len(result.Seats.Keep) == 0) {
		return ErrConflict
	}
	return numberError(err)
}

// reserveUnit 只做锁内试算，预览不写入席位。
func (x *localEntry) reserveUnit() error {
	q, err := x.seatOrder()
	if err != nil || x.seat.Reserve == nil {
		return ErrConflict
	}
	if !x.amendedDue.IsZero() && *x.seat.Reserve {
		return seatError(q.ReviewDateSeats(x.ctx, x.Tx, x.lookup.Day))
	}
	return seatError(q.ReviewSeats(x.ctx, x.Tx, *x.seat.Reserve && len(q.Carry) == 0))
}

// occupy 免预占政策到实际办理时才预约，随后整组转实并逐片记变更。
func (x *entryChanges) occupy(segment int64) error {
	if x.seat.Reserve == nil {
		return ErrConflict
	}
	// 免占已在同一事务的岗位复核中确认无预留，工号仍按原单核销。
	if x.rows.ExemptRef != nil {
		if *x.seat.Reserve || x.seat.Unit != "" {
			return ErrConflict
		}
		return nil
	}
	// 原岗沿用由锁内原片决定，不能按免预占再选号。
	if len(x.continued) > 0 {
		return x.continueOriginalUnits(segment)
	}
	if !*x.seat.Reserve {
		if err := x.reserveSeats(nil); err != nil {
			return err
		}
	}
	return x.bindReserved(segment)
}

// bindReserved 绑定前取全修订的预占片，只有成功后才入审计记录。
func (x *entryChanges) bindReserved(segment int64) error {
	doc := x.seatDocument()
	rows, err := x.bindEntrySeats(doc, segment)
	if err != nil {
		return err
	}
	// 不允许缺片或把他单已转实片当作首次登记。
	if len(rows) == 0 {
		return ErrConflict
	}

	for _, row := range rows {
		x.closeRow("SEAT", row.ID, row.Version)
	}
	return nil
}

// releaseHeld 退回、撤回和终止均核对关联改期及整个修订的发号预留。
func (t *approvalTicket) releaseHeld(action, proof string) error {
	if action == "EXCEPTION_RETURN" {
		action = "RETURN"
	}
	release := data.SeatRelease{Reason: action, Proof: proof, At: t.Now}
	r := t.row
	hold, err := t.Tx.HcmPerNumberHold.Query().Where(h.TenantID(r.TenantID), h.CaseID(r.CaseID), h.RevisionID(r.ID)).Only(t.ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	// 只从原受理号和目标公司恢复退额信息。
	if hold != nil {
		if r.AcceptNo == nil || *r.AcceptNo != hold.AcceptNo {
			return ErrConflict
		}
		release.Number = t.numberReference(*r.AcceptNo)
	}
	return seatError(t.seatDocument().Release(t.ctx, t.Tx, release))
}

// numberReference 只有跨雇主调入使用目标公司号段。
func (t *approvalTicket) numberReference(accept string) *data.NumberRequest {
	company, kind := t.record.CompanyKey, "ENTRY"
	if p := t.body.Term; p != nil && p.Target != nil {
		company, kind = p.Target.Company, "TRANSFER"
	}
	q := perstore.StaffLookup{TenantID: t.row.TenantID, Company: company}
	return &data.NumberRequest{Lookup: q, CaseID: t.row.CaseID, Revision: t.row.ID, AcceptNo: accept, Kind: kind, At: t.Now, Zone: t.team.Book.TimeZone}
}

// seatError 不向另一门店披露冲突的实际岗位或人员。
func seatError(err error) error {
	if errors.Is(err, orgfacts.ErrConflict) || errors.Is(err, orgfacts.ErrMissing) || errors.Is(err, orgfacts.ErrInvalid) || errors.Is(err, per.ErrZeroCapacity) || errors.Is(err, perstore.ErrSeriesChanged) || ent.IsConstraintError(err) {
		return ErrConflict
	}
	return err
}

// bindEntrySeats 改期时原单及全部已落实差额须一次性核销。
func (x *entryChanges) bindEntrySeats(doc data.SeatDocument, segment int64) ([]*ent.HcmPerSeat, error) {
	if !x.amendedDue.IsZero() {
		return doc.BindDateSeats(x.ctx, x.Tx, segment)
	}
	rows, err := doc.Reserved(x.ctx, x.Tx, x.rows.Segment)
	if err != nil {
		return nil, err
	}
	return rows, seatError(doc.BindSeats(x.ctx, x.Tx, segment))
}
