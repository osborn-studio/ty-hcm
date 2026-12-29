// 变更类型同笔提交类型轴、原段截止、接续依据、差额实占与审计。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// apply 沿用的占用只核不改，转免的在生效时退。实际新占的每片都必须来自本单预留。
func (w *relationWork) apply(log *changeBatch) error {
	if err := w.writeAxis(log); err != nil {
		return err
	}
	changes := w.seatChanges()
	if err := changes.apply(w, log); err != nil {
		return err
	}
	held, err := w.order.Document.BindRelation(w.ctx, w.Tx, w.job.ID, changes.numbers)
	if err != nil {
		return seatError(err)
	}
	// 主岗换组须与新待遇同一修订提交，不改工号与原试用起止。
	if err = w.writeRelationGroup(log); err != nil {
		return err
	}
	for _, r := range held {
		log.closeRow("SEAT", r.ID, r.Version)
	}
	return w.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(w.ctx)
}

// writeAxis 原类型保留到变更日前，后继已生效类型和 STATUS 不写。
func (w *relationWork) writeAxis(log *changeBatch) error {
	old := w.previous
	end := originalEnd(old.ValidUntil, h.ValidUntilIsNil, h.ValidUntil)
	err := w.Tx.HcmPerTerm.UpdateOne(old).Where(h.TenantID(w.q.Tenant), h.EmploymentID(w.job.ID), h.Axis("RELATION"), end, h.ReplacedByIsNil()).SetValidUntil(w.q.Day).Exec(w.ctx)
	if err != nil {
		return err
	}
	log.closeRow("RELATION", old.ID, 1)
	// 生效日期和新类型只取核准修订。
	row, err := w.Tx.HcmPerTerm.Create().SetTenantID(w.q.Tenant).SetOriginBookID(w.q.Book).SetRevisionID(w.row.ID).SetEmploymentID(w.job.ID).
		SetAxis("RELATION").SetValueKey(w.proof.Value).SetValidFrom(w.q.Day).SetNillableValidUntil(old.ValidUntil).SetProofRef(w.revisionRef()).Save(w.ctx)
	if err != nil {
		return err
	}
	log.add("RELATION", row.ID, 1)
	return nil
}

// relationSeats 变更日之前有免占期间的另开接续段，整段转占的保留原稳定段号。
type relationSeats struct {
	retained   []*ent.HcmPerSeat         // 同岗换组实际沿用的原片
	history    []*transferPart           // 整段退占只标替代号，不改原件日期
	whole, cut []predicate.HcmPerSegment // 两类原段的精确版本条件
	prior      []*ent.HcmPerBasis        // 要随原段截止的任职依据
	next       []*transferPart           // 要接续的原岗位
	release    []*ent.HcmPerSeat         // 转免时只退所选岗位实占
	numbers    []string                  // 本次预占的全部目标段号
}

// seatChanges 为原免占或新免占岗位生成实际变动，沿用岗位不能重复占用。
func (w *relationWork) seatChanges() relationSeats {
	var c relationSeats
	for i, p := range w.posts {
		r := p.Post
		if !r.SeatExempt && w.exemptRef(r) == nil {
			if w.group != nil && r.ID == w.segment.ID {
				c.keepPrimary(w, p)
			}
			continue
		}
		// 原来已免占且本次继续免占的段没有实占行可退。
		if w.exemptRef(r) == nil {
			c.numbers = append(c.numbers, w.needs[i].Job)
		} else if !r.ValidFrom.Before(w.q.Day) {
			c.history = append(c.history, p)
			continue
		} else {
			c.release = append(c.release, p.Seats...)
		}
		c.splitPost(p, w.q.Day)
	}
	return c
}

// splitPost 变更日以前的原段仍可回查原免占原因和当时的完整核准件。
func (c *relationSeats) splitPost(p *transferPart, day time.Time) {
	key := relationSegmentKey(p.Post)
	if !p.Post.ValidFrom.Before(day) {
		c.whole = append(c.whole, key)
		return
	}
	c.cut = append(c.cut, key)
	c.prior = append(c.prior, p.Basis...)
	c.next = append(c.next, p)
}

// apply 按两类批量处理，整段转占的原核准说明保留在历史 QUOTA 依据。
func (c *relationSeats) apply(w *relationWork, log *changeBatch) error {
	if err := w.retireHistory(log, c.history); err != nil {
		return err
	}
	if err := w.convert(c.whole, nil); err != nil {
		return err
	}
	if err := w.convert(c.cut, &w.q.Day); err != nil {
		return err
	}
	// 原段切分单独留存变更前版本。
	for _, p := range w.posts {
		if p.Post.SeatExempt || w.exemptRef(p.Post) != nil || (w.group != nil && p.Post.ID == w.segment.ID) {
			log.closeRow("SEGMENT", p.Post.ID, p.Post.Version)
		}
	}
	if len(c.cut) == 0 {
		return nil
	}
	// 截断任职及依据必须同成败，新增席位随后才能绑定。
	return c.continueChanges(w, log)
}

// continueChanges 批量退原实占并接续任职及各项依据。
func (c *relationSeats) continueChanges(w *relationWork, log *changeBatch) error {
	x := &transferChange{termChange: w.termChange}
	if err := x.releaseRows(log, c.release); err != nil {
		return err
	}
	if err := x.endBasis(log, c.prior); err != nil {
		return err
	}
	if err := w.continuePosts(log, c.next); err != nil {
		return err
	}
	return c.carryPrimary(w)
}

// convert 版本和核准期间须仍匹配，先前已经转占、换版的任职不能再次切段。
func (w *relationWork) convert(keys []predicate.HcmPerSegment, end *time.Time) error {
	if len(keys) == 0 {
		return nil
	}
	q := w.Tx.HcmPerSegment.Update().Where(s.TenantID(w.q.Tenant), s.EmploymentID(w.job.ID), s.ReplacedByIsNil(), s.Or(keys...)).AddVersion(1).SetUpdatedAt(w.Now)
	if end == nil {
		q.SetSeatExempt(false).ClearExemptRef()
	} else {
		q.SetValidUntil(*end)
	}
	n, err := q.Save(w.ctx)
	if err == nil && n != len(keys) {
		return ErrConflict
	}
	return err
}

// relationSegmentKey 原免占原因也须一致，实占段不得夹带原因。
func relationSegmentKey(r *ent.HcmPerSegment) predicate.HcmPerSegment {
	ref := s.ExemptRefIsNil()
	if r.ExemptRef != nil {
		ref = s.ExemptRef(*r.ExemptRef)
	}
	end := originalEnd(r.ValidUntil, s.ValidUntilIsNil, s.ValidUntil)
	return s.And(s.ID(r.ID), s.Version(r.Version), s.SeatExempt(r.SeatExempt), ref, end)
}
