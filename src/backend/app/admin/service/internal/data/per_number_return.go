// 只允许原单合法结束未用预留，等待、改期和结果未明不能退原号。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ReturnNumber 调用方已核原单状态、授权及执行回执，同一退还重放只读。
func ReturnNumber(ctx context.Context, tx *ent.Tx, q NumberRequest, reason string) error {
	switch reason {
	case "RETURN", "WITHDRAW", "CANCEL", "TERMINATE", "APPROVAL_END":
	default:
		return perstore.ErrSeriesChanged
	}
	if err := q.lock(ctx, tx); err != nil {
		return err
	}
	// 不能从单独退号入口绕开关联改期保护。
	doc := SeatDocument{TenantID: q.Lookup.TenantID, CaseID: q.CaseID, RevisionID: q.Revision}
	if err := doc.CheckChildren(ctx, tx); err != nil {
		return err
	}
	return q.returnLocked(ctx, tx)
}

// returnLocked 已确认关联业务全部结束，锁目标公司后按原受理修订核可退状态。
func (q NumberRequest) returnLocked(ctx context.Context, tx *ent.Tx) error {
	s, err := q.lockSeries(ctx, tx)
	if err != nil {
		return err
	}
	h, err := q.hold(ctx, tx, s)
	if err != nil {
		return err
	}
	return q.release(ctx, tx, h, s)
}

// release 不会让已用数量重新可领，也不删除原始受理时刻。
func (q NumberRequest) release(ctx context.Context, tx *ent.Tx, h *ent.HcmPerNumberHold, s *ent.HcmPerSeries) error {
	if h.State == "RETURNED" && h.EndedAt != nil {
		return nil
	}
	if h.OwnerID != nil || h.EndedAt != nil || h.State != "RESERVED" && h.State != "WAITING" {
		return perstore.ErrSeriesChanged
	}
	err := oneStaffRow(holdUpdate(tx, h).SetState("RETURNED").SetEndedAt(q.At).Save(ctx))
	// 只有真实可用的本代额度才能立即补给旧单。
	if err != nil || h.State != "RESERVED" || s.State != "NORMAL" || h.Generation != s.Generation {
		return err
	}
	return promoteWaiting(ctx, tx, s)
}

// holdUpdate 待退与用毕均按原行的状态和版本保护。
func holdUpdate(tx *ent.Tx, h *ent.HcmPerNumberHold) *ent.HcmPerNumberHoldUpdate {
	return tx.HcmPerNumberHold.Update().Where(hcmpernumberhold.TenantID(h.TenantID), hcmpernumberhold.ID(h.ID),
		hcmpernumberhold.Version(h.Version), hcmpernumberhold.State(h.State), hcmpernumberhold.EndedAtIsNil()).AddVersion(1)
}

// promoteWaiting 持有公司号段锁，未核清旧代次时不补扣也不抢发。
func promoteWaiting(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) error {
	next, err := tx.HcmPerNumberHold.Query().Where(hcmpernumberhold.TenantID(s.TenantID),
		hcmpernumberhold.SeriesID(s.ID), hcmpernumberhold.State("WAITING"), hcmpernumberhold.EndedAtIsNil()).
		Order(ent.Asc(hcmpernumberhold.FieldAcceptedAt, hcmpernumberhold.FieldAcceptSeq)).ForUpdate().First(ctx)
	// 无人等待就保留余额供下一单使用。
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 代次不一致须重核，不能把旧单误当作本代资格。
	if next.Generation != s.Generation || next.OwnerID != nil {
		return perstore.ErrSeriesChanged
	}
	return oneStaffRow(holdUpdate(tx, next).SetState("RESERVED").Save(ctx))
}
