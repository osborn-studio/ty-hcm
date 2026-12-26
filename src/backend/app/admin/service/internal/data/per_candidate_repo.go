// 在企业锁内批量锁定已核准证件标记、历史归属及同名人员，不按账套预先裁剪。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
)

// CandidateQuery 证件标记由受控资料服务提供，禁止外部传入。
type CandidateQuery struct {
	Tenant   int64  // 企业
	Name     string // 已规范化姓名
	Document string // 证件类别
	Marker   string // 核准匹配标记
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
	roots, err := q.roots(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	return candidateRows(rows, roots, hits)
}

// verified 已清原件仍按标记查重，只读人员号，查询中不装载密文。
func (q CandidateQuery) verified(ctx context.Context, tx *ent.Tx) (map[int64]bool, error) {
	rows, err := tx.HcmPerSecret.Query().Where(secret.TenantID(q.Tenant), secret.Item("ID"), secret.Marker(q.Marker),
		secret.PersonIDNotNil()).Select(secret.FieldID, secret.FieldPersonID).Order(ent.Asc(secret.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	hits := map[int64]bool{}
	for _, r := range rows {
		if r.PersonID == nil {
			return nil, roles.ErrConflict
		}
		hits[*r.PersonID] = true
	}
	return hits, q.historical(ctx, tx, hits)
}

// historical 有效和历史归属均参与冲突识别，已更正的错误标记不自动认领。
func (q CandidateQuery) historical(ctx context.Context, tx *ent.Tx, hits map[int64]bool) error {
	rows, err := tx.HcmPerIdentifier.Query().Where(id.TenantID(q.Tenant), id.Kind("VERIFIED"), id.ReplacedByIsNil(),
		id.Namespace(q.Document), id.ValueKey(q.Marker)).Order(ent.Asc(id.FieldID)).ForUpdate().All(ctx)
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
