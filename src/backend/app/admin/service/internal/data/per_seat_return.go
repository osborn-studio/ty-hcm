// 退回只动本次新预留的号额和席位，不释放原单及已转实的行。
package data

import (
	"context"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// SeatRelease 在原单状态、执行结果、授权均已重核后由服务端组装。
type SeatRelease struct {
	Reason string         // 结束动作
	Proof  string         // 本次释放的依据
	At     time.Time      // 经办时刻
	Number *NumberRequest // 原修订曾预留新号时必填
}

// Release 合法结束本修订，发生任何冲突要求调用方回滚整笔。
func (d SeatDocument) Release(ctx context.Context, tx *ent.Tx, r SeatRelease) error {
	if !r.valid() {
		return orgfacts.ErrInvalid
	}
	if err := lockStaffTenant(ctx, tx, d.TenantID); err != nil {
		return err
	}
	if _, err := d.lock(ctx, tx); err != nil {
		return err
	}
	if err := d.checkChildren(ctx, tx); err != nil {
		return err
	}
	// 先退号再锁编制，不能先释放再发现漏退号。
	if err := d.releaseNumber(ctx, tx, r); err != nil {
		return err
	}
	return d.releaseSeats(ctx, tx, r)
}

// releaseSeats 锁定范围不扩大到同一公司其他修订。
func (d SeatDocument) releaseSeats(ctx context.Context, tx *ent.Tx, r SeatRelease) error {
	rows, err := tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(d.TenantID), hcmperseat.OriginBookID(d.BookID),
		hcmperseat.RevisionID(d.RevisionID), hcmperseat.SupersededByIsNil()).Order(ent.Asc(hcmperseat.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	// 已消费不能按原预留撤回，已退重放必须有同一凭据。
	for _, row := range rows {
		if row.SegmentID != nil || row.State == "RELEASED" && (row.ReleaseRef == nil || *row.ReleaseRef != r.Proof) {
			return orgfacts.ErrConflict
		}
	}
	return d.returnHeld(ctx, tx, r, rows)
}

// valid 没有依据、执行结果待查、或审批改期都不能退。
func (r SeatRelease) valid() bool {
	switch r.Reason {
	case "RETURN", "WITHDRAW", "CANCEL", "TERMINATE", "APPROVAL_END":
		return !r.At.IsZero() && strings.TrimSpace(r.Proof) != ""
	default:
		return false
	}
}

// releaseNumber 本修订未留号才能单独退席。
func (d SeatDocument) releaseNumber(ctx context.Context, tx *ent.Tx, r SeatRelease) error {
	if r.Number != nil {
		if !r.Number.valid() || !d.sameNumber(r.Number) || !r.At.Equal(r.Number.At) {
			return orgfacts.ErrConflict
		}
		return r.Number.returnLocked(ctx, tx)
	}
	// 老号沿用与普通改期没有本修订新预留。
	exists, err := tx.HcmPerNumberHold.Query().Where(hcmpernumberhold.TenantID(d.TenantID),
		hcmpernumberhold.RevisionID(d.RevisionID)).Exist(ctx)
	if err == nil && exists {
		return orgfacts.ErrConflict
	}
	return err
}

// returnHeld 按每行原版本更新，已退不重复写，部分失败必须整体回滚。
func (d SeatDocument) returnHeld(ctx context.Context, tx *ent.Tx, r SeatRelease, rows []*ent.HcmPerSeat) error {
	returns, err := perstore.SeatReturns(d.TenantID, d.RevisionID, rows)
	if err != nil || len(returns) == 0 {
		return err
	}
	n, err := heldUpdate(tx, d.TenantID, d.RevisionID, returns).SetState("RELEASED").SetReleasedAt(r.At).SetReleaseRef(r.Proof).Save(ctx)
	if err == nil && n != len(returns) {
		return orgfacts.ErrConflict
	}
	return err
}

// heldUpdate 版本条件和未消费状态一并匹配。
func heldUpdate(tx *ent.Tx, tenant, revision int64, returns []perstore.SeatReturn) *ent.HcmPerSeatUpdate {
	keys := make([]predicate.HcmPerSeat, 0, len(returns))
	for _, v := range returns {
		keys = append(keys, hcmperseat.And(hcmperseat.ID(v.ID), hcmperseat.Version(v.Version)))
	}
	// 只有本次新增、尚未消费的完整批次能被退还。
	return tx.HcmPerSeat.Update().Where(hcmperseat.TenantID(tenant), hcmperseat.RevisionID(revision),
		hcmperseat.State("HELD"), hcmperseat.SegmentIDIsNil(), hcmperseat.SupersededByIsNil(), hcmperseat.Or(keys...)).AddVersion(1)
}
