// 接手核查组沿用本修订姓名证件依据，在企业锁内重建当前人档和工作集合。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"

	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// TakeoverNameSet 仅供本次接手使用，不向处置页输出人员或证件标记。
func (store SecretRepo) TakeoverNameSet(ctx context.Context, tx *ent.Tx, op *perstore.Takeover, people []*ent.HcmPerPerson) error {
	d := op.Docket
	rows, err := store.takeoverRows(ctx, tx, d, people)
	if err != nil {
		return err
	}
	// 现根有多份工作或多个别名时，所有使用范围都进入同一摘要。
	q := ProfileWorkQuery{Tenant: d.TenantID, At: op.At}
	if err = q.nameWorks(ctx, tx, rows); err != nil {
		return err
	}
	// 候选仍有效的旧件会在新任务下独立复制，本代摘要按可核看状态冻结。
	copies, err := loadNameCopyBatch(ctx, tx, d, people)
	if err != nil {
		return err
	}
	for i := range rows {
		if st := copies.state(rows[i].ID); st != "" {
			rows[i].Photo = st
		}
	}
	op.NameDigest = takeoverSet(op, rows).Digest()
	if op.NameDigest == "" {
		return roles.ErrConflict
	}
	return nil
}

// takeoverRows 真实表单必须和原件核看使用同一姓名、证件及历史标记重查，不能沿用已经失效的成员。
func (store SecretRepo) takeoverRows(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, people []*ent.HcmPerPerson) ([]perstore.Candidate, error) {
	var f FormContent
	if len(d.Form) > 0 && json.Unmarshal(d.Form, &f) != nil {
		return nil, roles.ErrConflict
	}
	if f.Fields["identity.number"].Ref > 0 || f.Fields["name"].Ref > 0 {
		q, err := store.EntryCandidate(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		return q.sameCandidates(ctx, tx, people)
	}
	// 旧登记没有密封表单时，只复建原有姓名线索，不推断证件已核准。
	roots, err := (CandidateQuery{Tenant: d.TenantID}).roots(ctx, tx, people)
	if err != nil {
		return nil, err
	}
	return candidateRows(people, roots, nil)
}

// sameCandidates 审批入口和查重入口均按原档号升序读。全集变化先作废旧组，不将新候选漏在接手范围外。
func (q CandidateQuery) sameCandidates(ctx context.Context, tx *ent.Tx, people []*ent.HcmPerPerson) ([]perstore.Candidate, error) {
	rows, err := LockCandidates(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(people) {
		return nil, roles.ErrConflict
	}
	for i, v := range people {
		if rows[i].ID != v.ID || rows[i].Version != v.Version {
			return nil, roles.ErrConflict
		}
	}
	return rows, nil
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
		// 来源已核实可复制的照片优先，否则沿用旧代记录的照片状态。
		if rows[i].Photo == "" {
			rows[i].Photo = photos[r.ID]
		}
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

// CopyNameOriginals 新代核对行落库后复制候选旧件并标记本任务照片可用。
func (r SecretRepo) CopyNameOriginals(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, d *ent.HcmPerDocket, rows []*ent.HcmPerReview) error {
	if tx == nil || cmd == nil || d == nil || len(rows) == 0 {
		return roles.ErrInvalid
	}
	var ids []int64
	for _, row := range rows {
		if row.CandidateID != nil {
			ids = append(ids, *row.CandidateID)
		}
	}
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(people) != len(ids) {
		return roles.ErrConflict
	}
	copies, err := loadNameCopyBatch(ctx, tx, d, people)
	if err != nil {
		return err
	}
	byID := map[int64]*ent.HcmPerPerson{}
	for _, person := range people {
		byID[person.ID] = person
	}
	for _, row := range rows {
		if row.CandidateID == nil {
			continue
		}
		state := copies.state(*row.CandidateID)
		if state == "AVAILABLE" {
			if err = copies.copy(ctx, tx, r, d, byID[*row.CandidateID], row.ID, cmd.ID); err != nil {
				return err
			}
		}
		if state != "" {
			if err = tx.HcmPerReview.UpdateOne(row).SetPhotoState(state).Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}
