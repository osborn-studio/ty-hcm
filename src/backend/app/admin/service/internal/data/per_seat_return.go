// 在审子单只退本次新增，整单终止退清原单和已落实改期的剩余席位。
package data

import (
	"context"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	execution "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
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
	// 整单终止须在退号前先核清所有修订的执行结果与历史退占。
	if r.Reason == "TERMINATE" {
		return d.closeEntry(ctx, tx, r)
	}
	if err := d.CheckChildren(ctx, tx); err != nil {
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

// ClosingSeats 在原单锁内核清所有关联单，预览与实际关闭共用同一组占用。
func (d SeatDocument) ClosingSeats(ctx context.Context, tx *ent.Tx) ([]*ent.HcmPerSeat, error) {
	return d.closingSeats(ctx, tx, "")
}

// closingSeats 预览只认可已落实改期的历史凭据，实际终止还允许本次同据重放。
func (d SeatDocument) closingSeats(ctx context.Context, tx *ent.Tx, proof string) ([]*ent.HcmPerSeat, error) {
	if err := d.CheckChildren(ctx, tx); err != nil {
		return nil, err
	}
	ids, proofs, err := d.appliedDates(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 原修订与已落实改期的历史释放行也要核验，不跨根单、账套及原修订。
	rows, err := tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(d.TenantID), hcmperseat.OriginBookID(d.BookID),
		hcmperseat.RevisionIDIn(append(ids, d.RevisionID)...), hcmperseat.SupersededByIsNil()).Order(ent.Asc(hcmperseat.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if proof != "" {
		proofs[proof] = true
	}
	return remainingSeats(rows, proofs)
}

// appliedDates 关联修订已通过结束凭据检查，按执行结果区分落实与退回或终止。
func (d SeatDocument) appliedDates(ctx context.Context, tx *ent.Tx) ([]int64, map[string]bool, error) {
	proofs := make(map[string]bool)
	var ids []int64
	err := tx.HcmPerDocket.Query().Where(docket.TenantID(d.TenantID), docket.BookID(d.BookID), docket.RootCaseID(d.CaseID),
		docket.Kind("ENTRY_DATE"), docket.ParentRevisionID(d.RevisionID)).Select(docket.FieldRevisionID).Scan(ctx, &ids)
	if err != nil || len(ids) == 0 {
		return nil, proofs, err
	}
	// 落实改期时退片所用的冻结摘要也是该次执行的输入摘要。
	rows, err := tx.HcmExecution.Query().Where(execution.TenantID(d.TenantID), execution.BookID(d.BookID), execution.RevisionIDIn(ids...),
		execution.State("APPLIED")).Select(execution.FieldRevisionID, execution.FieldInputDigest).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	var applied []int64
	for _, row := range rows {
		applied = append(applied, row.RevisionID)
		proofs[row.InputDigest] = true
	}
	return applied, proofs, nil
}

// remainingSeats 不覆盖已退凭据，转实或状态不明时整单拒绝。
func remainingSeats(rows []*ent.HcmPerSeat, proofs map[string]bool) ([]*ent.HcmPerSeat, error) {
	held := rows[:0]
	for _, row := range rows {
		if row.SegmentID != nil {
			return nil, orgfacts.ErrConflict
		}
		// 推迟时使用改期自己的凭据，不能要求与后来的整单关闭相同。
		if row.State == "RELEASED" && row.ReleasedAt != nil && row.ReleaseRef != nil && strings.TrimSpace(*row.ReleaseRef) != "" && proofs[*row.ReleaseRef] {
			continue
		}
		if row.State != "HELD" || row.ReleasedAt != nil || row.ReleaseRef != nil {
			return nil, orgfacts.ErrConflict
		}
		held = append(held, row)
	}
	return held, nil
}

// closeEntry 号额归原修订，剩余片按各自修订、行号和原版本批量退回。
func (d SeatDocument) closeEntry(ctx context.Context, tx *ent.Tx, r SeatRelease) error {
	rows, err := d.closingSeats(ctx, tx, r.Proof)
	if err != nil {
		return err
	}
	if err = d.releaseNumber(ctx, tx, r); err != nil || len(rows) == 0 {
		return err
	}
	// 任意一片发生变化时整个关单事务回滚。
	n, err := d.dateUpdate(tx, rows).SetState("RELEASED").SetReleaseRef(r.Proof).SetReleasedAt(r.At).Save(ctx)
	if err == nil && n != len(rows) {
		return orgfacts.ErrConflict
	}
	return err
}
