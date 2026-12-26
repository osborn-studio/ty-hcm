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
	s, err := q.lockSeries(ctx, tx)
	if err != nil {
		return err
	}
	h, err := q.hold(ctx, tx, s)
	if err != nil {
		return err
	}
	return q.release(ctx, tx, h)
}

// release 不会让已用数量重新可领，也不删除原始受理时刻。
func (q NumberRequest) release(ctx context.Context, tx *ent.Tx, h *ent.HcmPerNumberHold) error {
	if h.State == "RETURNED" && h.EndedAt != nil {
		return nil
	}
	if h.OwnerID != nil || h.EndedAt != nil || h.State != "RESERVED" && h.State != "WAITING" {
		return perstore.ErrSeriesChanged
	}
	return oneStaffRow(holdUpdate(tx, h).SetState("RETURNED").SetEndedAt(q.At).Save(ctx))
}

// holdUpdate 待退与用毕均按原行的状态和版本保护。
func holdUpdate(tx *ent.Tx, h *ent.HcmPerNumberHold) *ent.HcmPerNumberHoldUpdate {
	return tx.HcmPerNumberHold.Update().Where(hcmpernumberhold.TenantID(h.TenantID), hcmpernumberhold.ID(h.ID),
		hcmpernumberhold.Version(h.Version), hcmpernumberhold.State(h.State), hcmpernumberhold.EndedAtIsNil()).AddVersion(1)
}
