// 审批只复验送审已经取得的号额或旧号，缺额不得在审批阶段补预订。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// CheckReservation 依据同一企业、雇主和受理修订核验，接收和最终批准共用。
func (q NumberRequest) CheckReservation(ctx context.Context, tx *ent.Tx) error {
	if err := q.lock(ctx, tx); err != nil {
		return err
	}
	no, err := q.Lookup.Resolve()
	if err != nil {
		return err
	}
	// 经核准的原号不占新号，不能切到别人的预留。
	if no != "" {
		return q.checkExistingOwner(ctx, tx, no)
	}
	s, err := q.lockSeries(ctx, tx)
	if err != nil {
		return err
	}
	return q.confirmHold(ctx, tx, s)
}

// confirmHold 冻结、升代、退回、已发、换单或缺少本单预留都不得通过。
func (q NumberRequest) confirmHold(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) error {
	// 只读取既有受理，不能在号段恢复后为本次批准另取次序。
	if err := staffAvailability(s); err != nil {
		return err
	}
	if _, err := q.lockedStaffRule(ctx, tx, s); err != nil {
		return err
	}
	// 在号段锁内核本修订未消费的同代留额。
	hold, err := q.hold(ctx, tx, s)
	if err != nil {
		return err
	}
	if hold.OwnerID != nil {
		return perstore.ErrSeriesChanged
	}
	_, err = currentReservation(hold, s.Generation)
	return err
}

// checkExistingOwner 原号只复核归属，不能将新号留额偷偷改成返聘。
func (q NumberRequest) checkExistingOwner(ctx context.Context, tx *ent.Tx, no string) error {
	held, err := tx.HcmPerNumberHold.Query().Where(h.TenantID(q.Lookup.TenantID), h.RevisionID(q.Revision)).Exist(ctx)
	if err != nil {
		return err
	}
	if held {
		return perstore.ErrSeriesChanged
	}
	_, err = q.reuse(ctx, tx, no)
	return err
}
