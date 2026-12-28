// 新原单以业务根拦重。旧受理仍用原来源与座位，不追建虚假在办。
package directory

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reserveDocket 送审时入职核对已持有的在办，其他原单才新占对应业务轴。
func (t *approvalTicket) reserveDocket() error {
	if t.owners == nil || t.body.ExitLink != nil {
		return nil
	}
	d := t.owners.docket
	if d.Kind == "ENTRY_DATE" {
		return nil
	}
	if d.Kind != "ENTRY" {
		return t.reserveMove(d)
	}
	// 发起已建在办，不允许在提交时给失效原单补造。
	held, err := t.openDocketExclusion(d).Where(e.Kind("ENTRY")).Exist(t.ctx)
	if err == nil && !held {
		return ErrConflict
	}
	return err
}

// reserveMove 调动同时保护转出与接收范围，任一侧失败由外层整笔回滚。
func (t *approvalTicket) reserveMove(d *ent.HcmPerDocket) error {
	slot := *d
	if d.Kind != "EXIT_REPLACE" {
		slot.Kind = t.sourceKind()
	}
	if err := reserveDocket(t.ctx, t.Tx, &slot); err != nil {
		return err
	}
	p := t.body.Term
	if p == nil || p.Axis != "TRANSFER" || p.Target == nil || p.Target.Company == slot.CompanyKey {
		return nil
	}
	slot.CompanyKey = p.Target.Company
	return reserveDocket(t.ctx, t.Tx, &slot)
}

// reserveDocket 将唯一占用冲突折算为业务冲突，保留原锁定与原因。
func reserveDocket(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	err := perstore.ReserveDocket(ctx, tx, d)
	if errors.Is(err, flow.ErrInvalid) {
		return ErrInvalid
	}
	if errors.Is(err, flow.ErrConflict) {
		return ErrConflict
	}
	return err
}

// openDocketExclusion 保留企业级排他，但只能归还本原单当前修订持有的键。
func (t *approvalTicket) openDocketExclusion(d *ent.HcmPerDocket) *ent.HcmPerExclusionQuery {
	return t.Tx.HcmPerExclusion.Query().Where(e.TenantID(d.TenantID), e.CaseID(d.CaseID), e.RevisionID(d.RevisionID),
		e.SubjectKey(d.SubjectKey), e.CompanyKey(d.CompanyKey), e.ClosedAtIsNil())
}

// releaseDocket 批准前撤回和退回只释放非入职的在办，保留原修订的历史证据。
func (t *approvalTicket) releaseDocket(action, proof string) error {
	if t.pool == nil {
		return t.releaseHeld(action, proof)
	}
	d := t.pool.docket
	// 改期沿用原入职在办，不另占也不释放原单限制。
	if d.Kind == "ENTRY_DATE" {
		return t.releaseHeld(action, proof)
	}
	// 入职直到正式生效或整单取消才归还在办，撤回时保留至新修订。
	if d.Kind != "ENTRY" {
		n, err := t.Tx.HcmPerExclusion.Update().Where(e.TenantID(d.TenantID), e.CaseID(d.CaseID), e.RevisionID(d.RevisionID),
			e.ClosedAtIsNil()).SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Save(t.ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrConflict
		}
	}
	return t.releaseHeld(action, proof)
}

// docketParticipation 首次办理和自动开稿的 HANDLER 由 recordDocket 按经办代次核准，另存实际送审人。
func (t *approvalTicket) docketParticipation(c *ent.HcmCommand) error {
	if t.pool == nil || c.ActionCode != "PER_SUBMIT" && c.ActionCode != "PER_EXIT_REPLACE" && c.ActionCode != "PER_RESCHEDULE" {
		return t.poolEvidence(c)
	}
	return t.participate(c.ID, "SUBMITTER", nil)
}

// finishDocket 新稿沿用原入职在办，不得重新占位或让竞争发起插入间隙。
func (t *approvalTicket) finishDocket(c *ent.HcmCommand) error {
	if err := t.registerApprovedExit(c); err != nil {
		return err
	}
	if err := t.recordDocket(c); err != nil {
		return err
	}
	if t.owners == nil || t.Value.State != "DRAFT" || t.row.FormKey != "entry" {
		return nil
	}
	d := t.owners.docket
	if d.RevisionID == t.row.ID || t.row.PreviousID == nil || *t.row.PreviousID != d.RevisionID {
		return ErrConflict
	}
	// 同一事务条件切换原单当前版本与该主体所有未关闭的入职在办。
	n, err := t.Tx.HcmPerExclusion.Update().Where(e.TenantID(d.TenantID), e.CaseID(d.CaseID), e.RevisionID(d.RevisionID),
		e.CompanyKey(d.CompanyKey), e.SubjectKey(d.SubjectKey), e.Kind("ENTRY"), e.ClosedAtIsNil()).
		SetRevisionID(t.row.ID).SetUpdatedAt(t.Now).AddVersion(1).Save(t.ctx)
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}
