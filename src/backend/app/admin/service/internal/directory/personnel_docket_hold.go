// 新原单以业务根拦重。旧受理仍用原来源与座位，不追建虚假在办。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reserveDocket 送审时入职核对已持有的在办，其他原单才新占对应业务轴。
func (t *approvalTicket) reserveDocket() error {
	if t.owners == nil {
		return nil
	}
	d := t.owners.docket
	if d.Kind != "ENTRY" {
		slot := *d
		slot.Kind = t.sourceKind()
		return perstore.ReserveDocket(t.ctx, t.Tx, &slot)
	}
	// 发起已建在办，不允许在提交时给失效原单补造。
	held, err := t.openDocketExclusion(d).Where(e.Kind("ENTRY")).Exist(t.ctx)
	if err == nil && !held {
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
func (t *approvalTicket) releaseDocket(proof string) error {
	if t.pool == nil {
		return t.releaseHeld(proof)
	}
	d := t.pool.docket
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
	q := perstore.DocketRelease{Revision: t.row, At: t.Now, Proof: proof}
	return q.Release(t.ctx, t.Tx)
}

// docketParticipation 首次受理补齐本修订真实经办，已有发起或接手证据不重复记同一个人。
func (t *approvalTicket) docketParticipation(c *ent.HcmCommand) error {
	if t.pool == nil || c.ActionCode != "PER_SUBMIT" {
		return t.poolEvidence(c)
	}
	d := t.pool.docket
	known, err := t.Tx.HcmPerInvolvement.Query().Where(i.TenantID(d.TenantID), i.BookID(d.BookID), i.CaseID(d.CaseID),
		i.RevisionID(d.RevisionID), i.RoleCode("HANDLER"), i.RoleMemberID(d.OwnerMember), i.RoleBindingID(d.OwnerBindingID),
		i.RolePersonKey(t.me.Person), i.OwnerEpoch(d.OwnerEpoch)).Exist(t.ctx)
	if err != nil {
		return err
	}
	// 身份一致方能沿用本修订既有的经办凭据。
	if !known {
		if err = t.participate(c.ID, "HANDLER", nil); err != nil {
			return err
		}
	}
	return t.participate(c.ID, "SUBMITTER", nil)
}
