// 调动旧段、占用、接收责任与两侧变更一并提交。
package directory

import (
	"fmt"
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
	x.next.rows.EventID = log.event
	changes := entryChanges{localEntry: x.next, changeBatch: log}
	segment, err := x.receiveSegment(&changes)
	if err != nil {
		return err
	}
	// 接收方必须有核准的正式实占和责任。
	if err = x.writeGroup(log, segment); err != nil {
		return err
	}
	return changes.acceptTransfer(segment)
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
	if len(x.original) == 0 {
		return ErrConflict
	}
	// 过往有限片只登记释放，末片才按调出日收短。
	last := len(x.original) - 1
	if last > 0 {
		if err := x.closeSeats(log, 0, last); err != nil {
			return err
		}
	}
	return x.closeSeats(log, last, last+1)
}

// closeSeats 按已锁定的原片与版本分两批提交，禁止逐片改起日。
func (x *transferChange) closeSeats(log *changeBatch, from, until int) error {
	keys := make([]predicate.HcmPerSeat, 0, until-from)
	for _, old := range x.original[from:until] {
		end := originalEnd(old.ValidUntil, hcmperseat.ValidUntilIsNil, hcmperseat.ValidUntil)
		keys = append(keys, hcmperseat.And(hcmperseat.ID(old.ID), hcmperseat.Version(old.Version), end))
		log.closeRow("SEAT", old.ID, old.Version)
	}
	u := x.Tx.HcmPerSeat.Update().Where(hcmperseat.TenantID(x.q.Tenant), hcmperseat.SegmentID(x.segment.ID), hcmperseat.Or(keys...),
		hcmperseat.State("USED"), hcmperseat.SupersededByIsNil()).SetState("RELEASED").AddVersion(1).SetUpdatedAt(x.Now).SetReleasedAt(x.Now).SetReleaseRef(x.revisionRef())
	// 只有最后一个分段采用切断日，之前的有限段保留原有边界。
	if until == len(x.original) {
		u.SetValidUntil(x.q.Day)
	}
	n, err := u.Save(x.ctx)
	if err == nil && n != len(keys) {
		return ErrConflict
	}
	return err
}

// closeBasis 只关闭已核对的原段，逐行记录变化但批量落库。
func (x *transferChange) closeBasis(log *changeBatch) error {
	ids := make([]int64, 0, len(x.basis))
	for _, b := range x.basis {
		ids = append(ids, b.ID)
		log.closeRow("BASIS", b.ID, 1)
	}
	n, err := x.Tx.HcmPerBasis.Update().Where(hcmperbasis.TenantID(x.q.Tenant), hcmperbasis.IDIn(ids...), hcmperbasis.ValidUntilIsNil()).
		SetValidUntil(x.q.Day).Save(x.ctx)
	if err == nil && n != len(ids) {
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
