// 调动旧段、占用、接收责任与两侧变更一并提交。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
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
	old := x.original
	end := originalEnd(old.ValidUntil, hcmperseat.ValidUntilIsNil, hcmperseat.ValidUntil)
	err := x.Tx.HcmPerSeat.UpdateOne(old).Where(hcmperseat.Version(old.Version), hcmperseat.State("USED"), end).
		SetValidUntil(x.q.Day).AddVersion(1).SetUpdatedAt(x.Now).SetReleasedAt(x.Now).
		SetReleaseRef(x.revisionRef()).SetState("RELEASED").Exec(x.ctx)
	if err != nil {
		return err
	}
	log.closeRow("SEAT", old.ID, old.Version)
	return nil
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
	seat, err := x.occupy(segment)
	if err != nil {
		return err
	}
	if err = x.writeBasis(segment); err != nil {
		return err
	}
	// 实际预占转为实占时保留原版本。
	x.add("SEGMENT", segment, 1)
	if x.held == nil {
		x.add("SEAT", seat.ID, seat.Version)
	} else {
		x.closeRow("SEAT", seat.ID, x.held.Version)
	}
	return x.Tx.HcmPerChange.CreateBulk(x.changes...).Exec(x.ctx)
}
