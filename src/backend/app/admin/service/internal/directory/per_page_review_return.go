// 无合格核对人时独立退回，不写核对人、核看凭据或通过结论。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	claim "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	effect "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	group "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	line "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// returnReview 仅处理当次定位的未决行，原核对保留历史，经办退回不签核对意见。
func (p *reviewPlan) returnReview(reason int64) error {
	if len(p.ids) != 0 || len(p.rows) == 0 {
		return ErrConflict
	}
	doc := p.owners.docket
	ids := nameReviewIDs(p.rows)
	if err := p.markReturned(reason, ids); err != nil {
		return err
	}
	in := nameRefreshInput{ticket: p.approvalTicket, at: p.Now}
	if err := in.closeNameSources(doc, ids); err != nil {
		return err
	}
	return p.finishReturn()
}

// markReturned 只结束当前代的指定核对行。
func (p *reviewPlan) markReturned(reason int64, ids []int64) error {
	doc := p.owners.docket
	u := p.Tx.HcmPerReview.Update().Where(r.TenantID(doc.TenantID), r.BookID(doc.BookID), r.RevisionID(doc.RevisionID),
		r.IDIn(ids...), r.StateIn("PENDING", "BLOCKED"), r.DecidedAtIsNil(), r.Generation(p.rows[0].Generation))
	// 原工号原有说明由核对案保管，无人退回原因在本次处置命令下密封。
	if p.kind != "OLD_STAFF" {
		u.SetReasonRef(reason)
	}
	n, err := u.SetState("RETURNED").SetDecidedAt(p.Now).AddVersion(1).SetUpdatedAt(p.Now).Save(p.ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return ErrConflict
	}
	return nil
}

// finishReturn 原册不认领，换卡不换卡号，同名等待经办重新请人核对。
func (p *reviewPlan) finishReturn() error {
	doc := p.owners.docket
	switch p.kind {
	case "CARD":
		return data.ReleaseCardDocket(p.ctx, p.Tx, p.rows[0], p.Now)
	case "OPENING":
		return p.returnOpeningGroup()
	case "OLD_STAFF":
		x, err := p.staff.decodeOldStaff(doc)
		if err != nil {
			return err
		}
		_, err = x.finishReview("RETURNED")
		return err
	// 同名仍保留当前经办和独立退回原因。
	case "NAME":
		return p.Tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.MatchEpoch(doc.MatchEpoch)).SetUpdatedAt(p.Now).AddVersion(1).Exec(p.ctx)
	}
	return ErrConflict
}

// returnOpeningGroup 已有真实采用的组不得撤销。不将受理组内核对记为核准。
func (p *reviewPlan) returnOpeningGroup() error {
	doc := p.owners.docket
	used, err := p.Tx.HcmPerEffect.Query().Where(effect.TenantID(doc.TenantID), effect.RevisionID(doc.RevisionID)).Exist(p.ctx)
	if err != nil {
		return err
	}
	if used || doc.Stage != "REVIEW" || len(p.rows) != 1 {
		return ErrConflict
	}
	if err = p.closeOpeningLines(); err != nil {
		return err
	}
	// 每一独立人组均有自己的原修订和在办来源。
	if err = p.releaseOpeningGroup(); err != nil {
		return err
	}
	return p.finishOpeningGroup()
}

// finishOpeningGroup 只关闭本组对应的独立批次。
func (p *reviewPlan) finishOpeningGroup() error {
	doc := p.owners.docket
	g, err := p.Tx.HcmPerGroup.Query().Where(group.TenantID(doc.TenantID), group.BookID(doc.BookID), group.CaseID(doc.CaseID), group.RevisionID(doc.RevisionID), group.State("ACCEPTED")).Only(p.ctx)
	if err != nil {
		return err
	}
	closed, err := p.Tx.HcmPerGroup.UpdateOne(g).Where(group.Version(g.Version)).SetState("FAILED").SetIssueCode("RETURNED").AddVersion(1).SetUpdatedAt(p.Now).Save(p.ctx)
	if err != nil {
		return err
	}
	x := &openingSession{importSession: &importSession{workSession: p.workSession}, lookup: perstore.Lookup{Tenant: doc.TenantID, Book: doc.BookID}, frozen: p.opening}
	return x.closeOpeningBatch(closed)
}

// closeOpeningLines 原核对修订及导入行同时结束，防止回退到原待办。
func (p *reviewPlan) closeOpeningLines() error {
	doc := p.owners.docket
	n, err := p.Tx.HcmPerImportLine.Update().Where(line.TenantID(doc.TenantID), line.RevisionID(doc.RevisionID), line.ReviewID(p.rows[0].ID), line.State("PENDING")).
		SetState("RETURNED").AddVersion(1).SetUpdatedAt(p.Now).Save(p.ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return p.Tx.HcmRevision.UpdateOneID(doc.RevisionID).Where(v.TenantID(doc.TenantID), v.BookID(doc.BookID), v.CaseID(doc.CaseID), v.ApprovalState("PENDING"), v.CurrentStep(1)).
		SetApprovalState("RETURNED").SetDecisionReason("无人核对退回").ClearCurrentStep().SetDecidedAt(p.Now).AddVersion(1).SetUpdatedAt(p.Now).Exec(p.ctx)
}

// releaseOpeningGroup 只释放本组尚在处理的新增原号，保留其他公司及历史采用记录。
func (p *reviewPlan) releaseOpeningGroup() error {
	doc := p.owners.docket
	err := p.Tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.Stage("REVIEW"), d.Kind("REVIEW")).SetStage("RETURNED").AddVersion(1).SetUpdatedAt(p.Now).Exec(p.ctx)
	if err != nil {
		return err
	}
	return p.Tx.HcmPerClaim.Update().Where(claim.TenantID(doc.TenantID), claim.BookID(doc.BookID), claim.RevisionID(doc.RevisionID),
		claim.SourceSystem("PER"), claim.SourceKind("OPENING"), claim.SourceVersion("1"), claim.State("OPEN")).
		SetState("RELEASED").SetClosedAt(p.Now).SetUpdatedAt(p.Now).AddVersion(1).Exec(p.ctx)
}
