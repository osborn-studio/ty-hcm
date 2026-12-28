// 同名核查分别读取本人新证和本候选获准归单的独立副本，不以同名或同件内容代替人员归属。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameOriginalSet 先按实际核查行和完整组锁定候选，再由来源适配器给出可看原件。
func (k NameCommand) NameOriginalSet(ctx context.Context, tx *ent.Tx, v per.ViewRoute, store SecretRepo) ([]per.Original, error) {
	if tx == nil || v.Purpose != "NAME" || !v.Valid() || v.Review != k.Review || v.Generation != k.Generation || v.Revision != k.Set.Revision {
		return nil, roles.ErrConflict
	}
	if err := k.currentName(ctx, tx, v); err != nil {
		return nil, err
	}
	return k.sourceOriginals(ctx, tx, v, store)
}

// sourceOriginals 取件权限只属于本次核对来源，不能从普通查看继承。
func (k NameCommand) sourceOriginals(ctx context.Context, tx *ent.Tx, v per.ViewRoute, store SecretRepo) ([]per.Original, error) {
	row, err := tx.HcmPerReview.Query().Where(r.ID(v.Review), r.TenantID(v.Tenant), r.BookID(v.Book), r.RevisionID(v.Revision), r.Kind("NAME")).Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 来源原单按核对行所属类别定位，不写死入职单。
	src, d, err := NameSourceForReview(ctx, tx.Client(), row)
	if err != nil || d == nil {
		return nil, roles.ErrConflict
	}
	// 可看原件由来源适配器按本任务候选和授权生成。
	in := NameSourceInput{Review: row, Docket: d, Store: store, At: k.At, Command: k}
	if d.Kind != "ENTRY" {
		if _, err = in.SourceGrant(ctx, tx, src, v); err != nil {
			return nil, err
		}
	}
	return src.Originals(ctx, tx, in, v)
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
	row, err := tx.HcmPerReview.Query().Where(r.ID(v.Review), r.TenantID(v.Tenant), r.BookID(v.Book), r.RevisionID(v.Revision),
		r.Kind("NAME"), r.CandidateID(c.Candidate), r.Generation(v.Generation), r.Version(k.Expected),
		r.State("PENDING"), r.MatchEpoch(b.Epoch), r.SetDigest(c.Set), r.BasisDigest(b.Basis)).Only(ctx)
	if err != nil {
		return roles.ErrConflict
	}
	// 有件候选必须先看原件；无照片旧档须与核对行的缺件状态一致。
	state := candidatePhotoState(b, c.Candidate)
	if state == "" || row.PhotoState == nil || *row.PhotoState != state {
		return roles.ErrConflict
	}
	return nil
}

// candidatePhotoState 从冻结集取候选照片状态，未知状态不得继续。
func candidatePhotoState(s perstore.CandidateSet, candidate int64) string {
	for _, row := range s.Rows {
		if row.ID == candidate {
			return row.Photo
		}
	}
	return ""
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
	// 核看资格与能否直接提交分开，已生成的证据号不参与资格判断。
	c.Viewed, c.Allowed, c.Proof = false, true, 0
	if k.Set.Check(c) != "SUPPLEMENT" {
		return roles.ErrForbidden
	}
	return nil
}
