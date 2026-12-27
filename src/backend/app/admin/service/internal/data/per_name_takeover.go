// 接手核查组沿用本修订姓名证件依据，在企业锁内重建当前人档和工作集合。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// TakeoverNameSet 仅供本次接手使用，不向处置页输出人员或证件标记。
func TakeoverNameSet(ctx context.Context, tx *ent.Tx, op *perstore.Takeover, people []*ent.HcmPerPerson) error {
	d := op.Docket
	rows, err := takeoverRows(ctx, tx, d, people)
	if err != nil {
		return err
	}
	// 现根有多份工作或多个别名时，所有使用范围都进入同一摘要。
	q := ProfileWorkQuery{Tenant: d.TenantID, At: op.At}
	if err = q.nameWorks(ctx, tx, rows); err != nil {
		return err
	}
	op.NameDigest = takeoverSet(op, rows).Digest()
	if op.NameDigest == "" {
		return roles.ErrConflict
	}
	return nil
}

// takeoverRows 先还原现根，再合并原单证件的已核归属。
func takeoverRows(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, people []*ent.HcmPerPerson) ([]perstore.Candidate, error) {
	roots, err := (CandidateQuery{Tenant: d.TenantID}).roots(ctx, tx, people)
	if err != nil {
		return nil, err
	}
	hits, err := takeoverMarkers(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	return candidateRows(people, roots, hits)
}

// takeoverMarkers 历史登记可能只做过姓名核对，已有本单证件时按原件标记核实强匹配。
func takeoverMarkers(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (map[int64]bool, error) {
	var f FormContent
	if len(d.Form) > 0 && json.Unmarshal(d.Form, &f) != nil {
		return nil, roles.ErrConflict
	}
	ref := f.Fields["identity.number"].Ref
	if ref == 0 {
		return nil, nil
	}
	// 不打开证件原文，只取本单所指版本的标记。
	row, err := tx.HcmPerSecret.Query().Where(s.ID(ref), s.TenantID(d.TenantID), s.Item("ID")).Select(s.FieldMarker).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	if row.Marker == nil || !digestOK(*row.Marker) {
		return nil, roles.ErrConflict
	}
	return (CandidateQuery{Tenant: d.TenantID, Marker: *row.Marker}).verified(ctx, tx)
}

// nameWorks 将有效根及其别名一次映射到工作，避免逐候选查库。
func (q ProfileWorkQuery) nameWorks(ctx context.Context, tx *ent.Tx, rows []perstore.Candidate) error {
	ids, roots, err := q.nameRoots(ctx, tx, rows)
	if err != nil {
		return err
	}
	// 工作顺序与共用资料核验保持一致，实际截止按工作原账套计算。
	jobs, err := tx.HcmPerEmployment.Query().Where(e.TenantID(q.Tenant), e.PersonIDIn(ids...)).Order(e.ByID()).ForUpdate().All(ctx)
	if err != nil || len(jobs) == 0 {
		return err
	}
	uses, err := q.loadCutoffs(ctx, tx, jobs)
	if err != nil {
		return err
	}
	includeNameWorks(rows, roots, jobs, uses)
	return nil
}

// nameRoots 取当前组全部原档和已核实的别名。
func (q ProfileWorkQuery) nameRoots(ctx context.Context, tx *ent.Tx, rows []perstore.Candidate) ([]int64, map[int64]int64, error) {
	var ids []int64
	roots := map[int64]int64{}
	for _, v := range rows {
		ids = append(ids, v.Root)
		roots[v.Root] = v.Root
	}
	// 同一根下任一旧号的在职工作都须计入。
	aliases, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.State("MERGED"), p.CanonicalIDIn(ids...)).Select(p.FieldID, p.FieldCanonicalID).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range aliases {
		ids = append(ids, a.ID)
		roots[a.ID] = *a.CanonicalID
	}
	return ids, roots, nil
}

// includeNameWorks 只用未截止工作，按锁定次序放入候选。
func includeNameWorks(rows []perstore.Candidate, roots map[int64]int64, jobs []*ent.HcmPerEmployment, uses []ProfileUse) {
	employers := map[int64]int64{}
	for _, j := range jobs {
		employers[j.ID] = roots[j.PersonID]
	}
	byRoot := map[int64][]int64{}
	for _, u := range uses {
		id := employers[u.Work]
		byRoot[id] = append(byRoot[id], u.Work)
	}
	for i := range rows {
		rows[i].Works = byRoot[rows[i].Root]
	}
}

// takeoverSet 接手人纳入历任经办回避，只将本组用到的别名纳入冻结。
func takeoverSet(op *perstore.Takeover, rows []perstore.Candidate) perstore.CandidateSet {
	d := op.Docket
	handlers := append(slices.Clone(op.Parties.Handlers), op.Next.PersonKey)
	slices.Sort(handlers)
	set := perstore.CandidateSet{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Binding: op.Next.BindingID,
		Epoch: d.MatchEpoch + 1, Basis: d.BasisDigest, Subject: d.SubjectKey, Handlers: slices.Compact(handlers), Rows: rows}
	// 不继承旧经办的可见性，新核对人须重新验权。
	photos := map[int64]string{}
	for _, n := range op.Names {
		if n.PhotoState != nil {
			photos[*n.CandidateID] = *n.PhotoState
		}
	}
	keys := append([]string{d.SubjectKey}, set.Handlers...)
	for i, r := range rows {
		rows[i].Photo = photos[r.ID]
		keys = append(keys, r.Person, r.Owner)
	}
	set.Aliases = takeoverAliases(keys, op.Aliases)
	return set
}

// takeoverAliases 其他人的归并不应影响本次摘要。
func takeoverAliases(keys []string, aliases map[string]string) map[string]string {
	var out map[string]string
	for _, k := range keys {
		if owner := aliases[k]; owner != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[k] = owner
		}
	}
	return out
}
