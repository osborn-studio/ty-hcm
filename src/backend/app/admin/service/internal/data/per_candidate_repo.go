// 在企业锁内批量锁定已核准证件标记、历史归属及同名人员，不按账套预先裁剪。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	profile "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
)

// CandidateQuery 证件标记由受控资料服务提供，禁止外部传入。
type CandidateQuery struct {
	Tenant      int64  // 企业
	Name        string // 已规范化姓名
	Document    string // 证件类别
	Marker      string // 核准匹配标记
	legacy      string // 本次由资料库复算出的同号旧标记
	ExcludeRoot int64  // 资料更正排除本人根及其归并链
}

// LockCandidates 调用方另将未核登记冲突、整组人员、授权和原件状态装入同一快照。
func LockCandidates(ctx context.Context, tx *ent.Tx, q CandidateQuery) ([]perstore.Candidate, error) {
	if tx == nil || q.Tenant <= 0 || q.Document == "" || q.Name == "" || !digestOK(q.Marker) {
		return nil, roles.ErrInvalid
	}
	hits, err := q.verified(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 证件命中和姓名线索合为一次人员查询。
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.Or(
		p.IDIn(slices.Sorted(maps.Keys(hits))...), p.DisplayName(q.Name))).Order(ent.Asc(p.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	return q.candidateFamily(ctx, tx, rows, hits)
}

// candidateFamily 归并后按人员根排除资料更正本人。
func (q CandidateQuery) candidateFamily(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerPerson, hits map[int64]bool) ([]perstore.Candidate, error) {
	roots, err := q.roots(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	cands, err := candidateRows(rows, roots, hits)
	if err != nil || q.ExcludeRoot <= 0 {
		return cands, err
	}
	return excludeCandidateRoot(cands, q.ExcludeRoot), nil
}

// excludeCandidateRoot 本人在职同名或同证不算候选，归并到本人的别名同样排除。
func excludeCandidateRoot(rows []perstore.Candidate, root int64) []perstore.Candidate {
	out := make([]perstore.Candidate, 0, len(rows))
	for _, row := range rows {
		if row.ID == root || row.Root == root {
			continue
		}
		out = append(out, row)
	}
	return out
}

// verified 已清原件仍按标记查重，只读人员号，查询中不装载密文。
func (q CandidateQuery) verified(ctx context.Context, tx *ent.Tx) (map[int64]bool, error) {
	rows, err := tx.HcmPerSecret.Query().Where(secret.TenantID(q.Tenant), secret.Item("ID"), secret.MarkerIn(q.markers()...),
		secret.PersonIDNotNil()).Select(secret.FieldID, secret.FieldPersonID).Order(ent.Asc(secret.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	hits, err := q.adopted(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	return hits, q.historical(ctx, tx, hits)
}

// adopted 只认实际采用的证件版本。包含已结束版本，不依赖密文或清除时间。
func (q CandidateQuery) adopted(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSecret) (map[int64]bool, error) {
	hits := map[int64]bool{}
	if len(rows) == 0 {
		return hits, nil
	}
	owners := map[int64]int64{}
	for _, v := range rows {
		if v.PersonID == nil {
			return nil, roles.ErrConflict
		}
		owners[v.ID] = *v.PersonID
	}
	// 提交材料与正式资料可能同人同号，仍要逐个核准密文归属。
	versions, err := tx.HcmPerProfile.Query().Where(profile.TenantID(q.Tenant), profile.FieldCode("ID"), profile.SecretIDIn(slices.Sorted(maps.Keys(owners))...)).
		Select(profile.FieldSecretID, profile.FieldPersonID).Order(profile.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	return verifiedOwners(versions, owners)
}

// verifiedOwners 版本引用必须同时吻合资料号和人员号。
func verifiedOwners(versions []*ent.HcmPerProfile, owners map[int64]int64) (map[int64]bool, error) {
	hits := map[int64]bool{}
	for _, v := range versions {
		if v.SecretID == nil || owners[*v.SecretID] != v.PersonID {
			return nil, roles.ErrConflict
		}
		hits[v.PersonID] = true
	}
	return hits, nil
}

// historical 有效和历史归属均参与冲突识别，已更正的错误标记不自动认领。
func (q CandidateQuery) historical(ctx context.Context, tx *ent.Tx, hits map[int64]bool) error {
	query := tx.HcmPerIdentifier.Query().Where(id.TenantID(q.Tenant), id.Kind("VERIFIED"), id.ReplacedByIsNil(), id.ValueKeyIn(q.markers()...))
	if q.Document != "" {
		query.Where(id.Namespace(q.Document))
	}
	rows, err := query.Order(ent.Asc(id.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		hits[r.PersonID] = true
	}
	return nil
}

// roots 批量回读合并后的根，别名环或二次合并均停止。
func (q CandidateQuery) roots(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerPerson) (map[int64]*ent.HcmPerPerson, error) {
	roots := map[int64]*ent.HcmPerPerson{}
	var ids []int64
	for _, r := range rows {
		if r.CanonicalID != nil {
			ids = append(ids, *r.CanonicalID)
		}
		roots[r.ID] = r
	}
	return roots, q.lockRoots(ctx, tx, ids, roots)
}

// lockRoots 仅对有归并关系的候选补查现根。
func (q CandidateQuery) lockRoots(ctx context.Context, tx *ent.Tx, ids []int64, roots map[int64]*ent.HcmPerPerson) error {
	if len(ids) == 0 {
		return nil
	}
	owners, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, r := range owners {
		roots[r.ID] = r
	}
	return nil
}

// candidateRows 缺根或核准号悬空均不能当作无命中。
func candidateRows(rows []*ent.HcmPerPerson, roots map[int64]*ent.HcmPerPerson, hits map[int64]bool) ([]perstore.Candidate, error) {
	out := make([]perstore.Candidate, 0, len(rows))
	for _, r := range rows {
		owner := candidateOwner(r, roots)
		if owner == nil || owner.State != "ACTIVE" || owner.CanonicalID != nil {
			return nil, roles.ErrConflict
		}
		out = append(out, perstore.Candidate{ID: r.ID, Version: r.Version, Person: r.PersonKey, Strong: hits[r.ID],
			Root: owner.ID, RootVersion: owner.Version, Owner: owner.PersonKey})
		delete(hits, r.ID)
	}
	// 剩余标记未匹配到本企人员时停止。
	if len(hits) != 0 {
		return nil, roles.ErrConflict
	}
	return out, nil
}

// candidateOwner 只有经核准的归并档才可以指向另一人。
func candidateOwner(r *ent.HcmPerPerson, roots map[int64]*ent.HcmPerPerson) *ent.HcmPerPerson {
	if r.CanonicalID == nil {
		return r
	}
	if r.State != "MERGED" {
		return nil
	}
	return roots[*r.CanonicalID]
}

// RequireDocumentOwner 只取原申请的密封标记，提交和生效前均在企业锁内拒绝另一人占证。
func (a ProfileAdoption) RequireDocumentOwner(ctx context.Context, tx *ent.Tx) error {
	if tx == nil || a.Field != "ID" || a.Person <= 0 || a.Tenant <= 0 || a.Secret <= 0 {
		return roles.ErrInvalid
	}
	row, err := tx.HcmPerSecret.Query().Where(secret.ID(a.Secret), secret.TenantID(a.Tenant), secret.PersonID(a.Person),
		secret.Item("ID"), secret.PurgedAtIsNil(), secret.EraseState("OPEN")).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if row.Marker == nil || !digestOK(*row.Marker) {
		return roles.ErrConflict
	}
	// 只允许用本次提议复算同号标记，不从页面接收另一标记。
	q, err := a.proposedID(row)
	if err != nil {
		return err
	}
	hits, err := q.verified(ctx, tx)
	if err != nil {
		return err
	}
	return a.requireSameRoot(ctx, tx, hits)
}

// requireSameRoot 当前根及已核归并别名之外只要还有一个命中，均须另行查明。
func (a ProfileAdoption) requireSameRoot(ctx context.Context, tx *ent.Tx, hits map[int64]bool) error {
	ids, err := (ProfileWorkQuery{Tenant: a.Tenant, Person: a.Person}).roots(ctx, tx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		delete(hits, id)
	}
	if len(hits) != 0 {
		return ErrDifferentDocumentOwner
	}
	return nil
}
