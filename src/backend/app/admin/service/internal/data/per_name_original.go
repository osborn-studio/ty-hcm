// 同名核查分别读取本人新证和本候选获准归单的独立副本，不以同名或同件内容代替人员归属。
package data

import (
	"context"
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
func separateNameFiles(fresh per.OriginalSet, originals []per.Original) ([]per.Original, error) {
	for _, original := range originals {
		for _, file := range fresh.Files {
			if file.ID == original.ID || file.Secret == original.Secret {
				return nil, roles.ErrConflict
			}
		}
	}
	return append(fresh.Files, originals...), nil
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

// candidateFiles 只取该候选在本核对行的独立副本，整套回读，禁止缺件、串人或跨单。
func (k NameCommand) candidateFiles(ctx context.Context, tx *ent.Tx, v per.ViewRoute) ([]per.Original, error) {
	row, err := tx.HcmPerPerson.Query().Where(p.ID(k.Check.Candidate), p.Version(k.Check.Version), p.TenantID(v.Tenant)).Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return k.personNameFiles(ctx, tx, v, row.PersonKey)
}

// personNameFiles 用已确认的人员键限定本核对行的全部用途。
func (k NameCommand) personNameFiles(ctx context.Context, tx *ent.Tx, v per.ViewRoute, person string) ([]per.Original, error) {
	scope := nameCopyScope(v.Review, 1, 0)
	uses, err := tx.HcmPerRetention.Query().Where(u.TenantID(v.Tenant), u.BookID(v.Book), u.CaseID(v.Case), u.SubjectKey(person),
		u.Or(u.ScopeKey(scope), u.ScopeKeyHasPrefix(scope+"/")), u.State("OPEN")).All(ctx)
	if err != nil || len(uses) == 0 {
		return nil, roles.ErrConflict
	}
	// 每个用途的总件数和顺序都必须一致，旧单件仍使用原有名称。
	ids, err := orderedNameCopies(v.Review, uses)
	if err != nil {
		return nil, err
	}
	return k.copyFiles(ctx, tx, v, ids)
}

// orderedNameCopies 从用途恢复原单顺序，单面或单页失效不能降级为单件。
func orderedNameCopies(review int64, uses []*ent.HcmPerRetention) ([]int64, error) {
	byScope := map[string]int64{}
	for _, use := range uses {
		if !usable(use) || byScope[use.ScopeKey] != 0 {
			return nil, roles.ErrConflict
		}
		byScope[use.ScopeKey] = use.SecretID
	}
	// 缺任何一件时，剩余用途的件数或序号必然不符。
	ids := make([]int64, len(uses))
	for i := range ids {
		ids[i] = byScope[nameCopyScope(review, len(uses), i)]
		if ids[i] == 0 {
			return nil, roles.ErrConflict
		}
	}
	return ids, nil
}

// copyFiles 一次读取各件的密文定位和原件版本，传送时再逐件核对。
func (k NameCommand) copyFiles(ctx context.Context, tx *ent.Tx, v per.ViewRoute, ids []int64) ([]per.Original, error) {
	refs, err := tx.HcmPerSecret.Query().Where(s.TenantID(v.Tenant), s.PersonID(k.Check.Candidate), s.CaseID(v.Case), s.IDIn(ids...), s.Item("ASSET"),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).Select(s.FieldID, s.FieldUID).All(ctx)
	if err != nil || len(refs) != len(ids) {
		return nil, roles.ErrConflict
	}
	assets, err := tx.HcmPerAsset.Query().Where(a.TenantID(v.Tenant), a.SecretIDIn(ids...), a.SupersededAtIsNil()).All(ctx)
	if err != nil || len(assets) != len(ids) {
		return nil, roles.ErrConflict
	}
	return nameCopyFiles(v.Review, ids, mapSecrets(refs), assets)
}

// nameCopyFiles 核实完整正反面、明确合拍件或多页资料，不能借用其他类别。
func nameCopyFiles(review int64, ids []int64, refs map[int64]*ent.HcmPerSecret, assets []*ent.HcmPerAsset) ([]per.Original, error) {
	bySecret := map[int64]*ent.HcmPerAsset{}
	for _, asset := range assets {
		bySecret[asset.SecretID] = asset
	}
	files := make([]per.Original, len(ids))
	for i, id := range ids {
		a, ref := bySecret[id], refs[id]
		if a == nil || ref == nil {
			return nil, roles.ErrConflict
		}
		files[i] = per.Original{ID: a.ID, Secret: id, UID: ref.UID, Category: a.Category, Edition: a.Edition, Scope: nameCopyScope(review, len(ids), i)}
	}
	// 分类从独立副本取得，调用方不能自行减少必看件。
	set := per.OriginalSet{Document: "ID", Confirmed: files[0].Category == "ID_BOTH", Files: files}
	if files[0].Category == "ID_INFO" {
		set.Document, set.Other = "OTHER", true
	}
	if !set.Valid("APPROVAL") {
		return nil, roles.ErrConflict
	}
	return files, nil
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
