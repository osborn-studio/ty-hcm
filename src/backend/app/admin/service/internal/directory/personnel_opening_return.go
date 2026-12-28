// 合格核对人核清尚未采用后退回本人的整组，保留原件及原入职单。
package directory

import (
	claim "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	effect "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/roles"
)

// returnOpening 退回之前验证该修订没有真实采用记录，核对决定与全部释放同成败。
func (x *openingSession) returnOpening(ev OpeningEvidence) error {
	used, err := x.Tx.HcmPerEffect.Query().Where(effect.TenantID(x.lookup.Tenant), effect.RevisionID(x.rev.ID)).Exist(x.ctx)
	if err != nil {
		return err
	}
	if used {
		return roles.ErrConflict
	}
	if _, err = x.signOpening(ev); err != nil {
		return err
	}
	// 只解除本次原件及本组的在办，已采用原号不受影响。
	if err = x.releaseOpening(); err != nil {
		return err
	}
	group, err := x.Tx.HcmPerGroup.UpdateOne(x.group).SetState("FAILED").SetIssueCode("RETURNED").AddVersion(1).SetUpdatedAt(x.Now).Save(x.ctx)
	if err != nil {
		return err
	}
	return x.closeOpeningBatch(group)
}

// releaseOpening 按原主单和修订关闭在办，保留其他组和其他公司的单据。
func (x *openingSession) releaseOpening() error {
	q := x.lookup
	n, err := x.Tx.HcmPerDocket.Update().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.RevisionID(x.rev.ID), d.Kind("REVIEW"), d.Stage("REVIEW")).SetStage("RETURNED").AddVersion(1).SetUpdatedAt(x.Now).Save(x.ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return roles.ErrConflict
	}
	// 现职补缺可能没有新增占用，不能误关其他修订的来源。
	return x.Tx.HcmPerClaim.Update().Where(claim.TenantID(q.Tenant), claim.BookID(q.Book), claim.RevisionID(x.rev.ID),
		claim.SourceSystem("PER"), claim.SourceKind("OPENING"), claim.SourceVersion("1"), claim.SourceKeyIn(x.partOrigins()...), claim.State("OPEN")).
		SetState("RELEASED").SetClosedAt(x.Now).SetUpdatedAt(x.Now).AddVersion(1).Exec(x.ctx)
}
