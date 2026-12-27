// 同名核查分别读取本人新证和本候选获准归单的独立副本，不以同名或同件内容代替人员归属。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameOriginalSet 先按实际核查行和完整组锁定候选，再取得本修订的新证及本人的候选件。
func (k NameCommand) NameOriginalSet(ctx context.Context, tx *ent.Tx, v per.ViewRoute) ([]per.Original, error) {
	if tx == nil || v.Purpose != "NAME" || !v.Valid() || v.Review != k.Review || v.Generation != k.Generation || v.Revision != k.Set.Revision {
		return nil, roles.ErrConflict
	}
	if err := k.currentName(ctx, tx, v); err != nil {
		return nil, err
	}
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(v.Tenant), d.BookID(v.Book), d.CaseID(v.Case), d.RevisionID(v.Revision),
		d.MatchEpoch(k.Set.Epoch), d.OwnerEpoch(v.OwnerEpoch), d.BasisDigest(k.Set.Basis)).Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 新证必须是审批所认的完整组合，候选副本不在审批必看件中。
	fresh, err := DocketOriginals(row)
	if err != nil {
		return nil, err
	}
	original, err := k.candidateFile(ctx, tx, v)
	if err != nil {
		return nil, err
	}
	return separateNameFiles(fresh, original)
}

// separateNameFiles 候选的单人副本不能复用本人的现有材料。
func separateNameFiles(fresh per.OriginalSet, original per.Original) ([]per.Original, error) {
	for _, file := range fresh.Files {
		if file.ID == original.ID || file.Secret == original.Secret {
			return nil, roles.ErrConflict
		}
	}
	return append(fresh.Files, original), nil
}

// currentName 旧版、错候选、未决以外的核查不得再签发核看依据。
func (k NameCommand) currentName(ctx context.Context, tx *ent.Tx, v per.ViewRoute) error {
	c, b := k.Check, k.Set
	if v.Book != b.Book || v.Tenant != b.Tenant || b.Digest() != c.Set || v.Binding != c.Bound {
		return roles.ErrConflict
	}
	ok, err := tx.HcmPerReview.Query().Where(r.ID(v.Review), r.TenantID(v.Tenant), r.BookID(v.Book), r.RevisionID(v.Revision),
		r.Kind("NAME"), r.CandidateID(c.Candidate), r.PhotoState("AVAILABLE"), r.Generation(v.Generation), r.Version(k.Expected),
		r.State("PENDING"), r.MatchEpoch(b.Epoch), r.SetDigest(c.Set), r.BasisDigest(b.Basis)).Exist(ctx)
	if err != nil || !ok {
		return roles.ErrConflict
	}
	return nil
}

// candidateFile 只准使用当前候选人、当前核查号的单人密封副本，不回退到账套里同名人的照片。
func (k NameCommand) candidateFile(ctx context.Context, tx *ent.Tx, v per.ViewRoute) (per.Original, error) {
	row, err := tx.HcmPerPerson.Query().Where(p.ID(k.Check.Candidate), p.Version(k.Check.Version), p.TenantID(v.Tenant)).Only(ctx)
	if err != nil {
		return per.Original{}, roles.ErrConflict
	}
	scope := fmt.Sprintf("name/%d", v.Review)
	use, err := tx.HcmPerRetention.Query().Where(u.TenantID(v.Tenant), u.BookID(v.Book), u.CaseID(v.Case), u.SubjectKey(row.PersonKey),
		u.ScopeKey(scope), u.State("OPEN")).Only(ctx)
	if err != nil {
		return per.Original{}, roles.ErrConflict
	}
	// 按用途取件，真正传送前 0021 还会复核每份用途、来源及密文是否仍可用。
	ref, err := tx.HcmPerSecret.Query().Where(s.TenantID(v.Tenant), s.PersonID(row.ID), s.CaseID(v.Case), s.ID(use.SecretID), s.Item("ASSET")).
		Select(s.FieldID, s.FieldUID).Only(ctx)
	if err != nil {
		return per.Original{}, roles.ErrConflict
	}
	file, err := tx.HcmPerAsset.Query().Where(a.TenantID(v.Tenant), a.SecretID(ref.ID), a.SupersededAtIsNil(), a.CategoryIn("ID_FRONT", "ID_INFO", "ID_BOTH")).Only(ctx)
	if err != nil {
		return per.Original{}, roles.ErrConflict
	}
	return per.Original{ID: file.ID, Secret: ref.ID, UID: ref.UID, Category: file.Category, Edition: file.Edition, Scope: scope}, nil
}

// NameShown 只为同名用途闭合展示环节，普通预览或审批记录均不可替代。
func (r ViewRepo) NameShown(ctx context.Context, t per.ViewTicket) error {
	if t.Request.Route.Purpose != "NAME" {
		return roles.ErrForbidden
	}
	_, err := r.transition(ctx, t, "VIEWED")
	return err
}

// CanViewName 使用核实命令的完整回避和资格规则，核看状态必须由查阅流程随后另验。
func (k NameCommand) CanViewName() error {
	c := k.Check
	c.Viewed, c.Allowed = false, true
	if k.Set.Check(c) != "SUPPLEMENT" {
		return roles.ErrForbidden
	}
	return nil
}
