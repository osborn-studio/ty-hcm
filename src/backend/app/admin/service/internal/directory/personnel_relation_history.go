// 已结束兼岗整段退占时原件不截短，明细随类型变更冻结并逐行引用。
package directory

import (
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// wholeHistory 仅补办已结束的实占兼岗，不得覆盖已释放的占用或再次办理。
func (w *relationWork) wholeHistory(p *transferPart) bool {
	r := p.Post
	today, err := w.businessToday()
	if err != nil || r.Kind != "PART_TIME" || r.SeatExempt || r.ValidUntil == nil || r.ValidUntil.Format(time.DateOnly) > today {
		return false
	}
	for _, seat := range p.Seats {
		if seat.State != "USED" || seat.ValidUntil == nil {
			return false
		}
	}
	return len(p.Seats) > 0
}

// returnItem 与 per_seat_image 使用同一原件格式，空后像必须明确列出全部退回日期。
func returnItem(r *ent.HcmPerSeat, post *ent.HcmPerSegment) map[string]any {
	from, until := r.ValidFrom.Format(time.DateOnly), r.ValidUntil.Format(time.DateOnly)
	before := map[string]any{
		"revisionId": fmt.Sprint(r.RevisionID), "version": fmt.Sprint(r.Version), "segmentId": fmt.Sprint(post.ID),
		"sliceNo": r.SliceNo, "quotaKey": r.QuotaKey, "unitKey": r.UnitKey, "occupancyKey": r.OccupancyKey,
		"shareKey": r.ShareKey, "amount": r.Amount, "state": r.State, "validFrom": from, "validUntil": until,
	}
	return map[string]any{"before": before, "after": map[string]any{}, "removed": []map[string]string{{"validFrom": from, "validUntil": until}},
		"segment": post.SegmentNo, "position": post.PositionKey, "postVersion": fmt.Sprint(post.Version), "employment": fmt.Sprint(post.EmploymentID)}
}

// historyPlan 每次由锁内重新装载的原件生成，禁止客户端传入替代号或差额。
func (w *relationWork) historyPlan() map[string]any {
	plan := map[string]any{}
	for _, p := range w.posts {
		if p.Post.ValidFrom.Before(w.q.Day) || w.exemptRef(p.Post) == nil {
			continue
		}
		for _, r := range p.Seats {
			plan[fmt.Sprint(r.ID)] = returnItem(r, p.Post)
		}
	}
	return plan
}

// retireHistory 标记原片并变更任职的当前占免结论，原核准来源及期间均保留。
func (w *relationWork) retireHistory(log *changeBatch, rows []*transferPart) error {
	if len(rows) == 0 {
		return nil
	}
	var segments []predicate.HcmPerSegment
	var seats []predicate.HcmPerSeat
	for _, p := range rows {
		segments = append(segments, relationSegmentKey(p.Post))
		for _, r := range p.Seats {
			seats = append(seats, u.And(u.ID(r.ID), u.Version(r.Version), u.SegmentID(p.Post.ID)))
			log.closeRow("SEAT", r.ID, r.Version)
		}
	}
	// 延迟保护在命令、变更和最终回执全部写入后再核对。
	if err := w.markHistory(log, seats); err != nil {
		return err
	}
	return w.exemptHistory(segments)
}

// exemptHistory 只写入本次核准原因，原岗版本不符则整单回滚。
func (w *relationWork) exemptHistory(segments []predicate.HcmPerSegment) error {
	n, err := w.Tx.HcmPerSegment.Update().Where(s.TenantID(w.q.Tenant), s.EmploymentID(w.job.ID), s.ReplacedByIsNil(), s.Or(segments...)).
		SetSeatExempt(true).SetExemptRef(w.body.RelationExempt.Ref).AddVersion(1).SetUpdatedAt(w.Now).Save(w.ctx)
	if err == nil && n != len(segments) {
		return ErrConflict
	}
	return err
}

// markHistory 同一命令绑定本单冻结的前后像，已被其他动作消耗的版本不能重试。
func (w *relationWork) markHistory(log *changeBatch, seats []predicate.HcmPerSeat) error {
	n, err := w.Tx.HcmPerSeat.Update().Where(u.TenantID(w.q.Tenant), u.OriginBookID(w.q.Book), u.Or(seats...), u.State("USED"), u.SupersededByIsNil()).
		SetSupersededBy(w.row.ID).AddVersion(1).SetUpdatedAt(w.Now).Save(w.ctx)
	if err != nil {
		return err
	}
	if n != len(seats) {
		return ErrConflict
	}
	// 数据库还将逐项比对送审快照、实际原片及占免原因。
	raw, err := json.Marshal(w.historyPlan())
	if err != nil {
		return err
	}
	return w.Tx.HcmPerEvidence.Create().SetTenantID(w.q.Tenant).SetBookID(w.q.Book).SetRevisionID(w.row.ID).
		SetMemberID(int64(w.me.MembershipID)).SetBindingID(w.me.BindingID).SetActorKey(w.me.Person).
		SetCommandID(log.cmd).SetEventKey("SEAT_REPLACE").SetEdition(1).SetBasis(raw).SetDigest(orgDigest(raw)).Exec(w.ctx)
}
