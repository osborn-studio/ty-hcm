// 同一企业中的多个原单按姓名、证件类型和核准标记分组，共用一次档案与归并读取。
package data

import (
	"context"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	profile "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// nameMatchIndex 对相同标记的各份原单独立记录强命中。
type nameMatchIndex struct {
	tenant  int64                    // 当前企业
	markers map[string][]int64       // 两种核准标记到原单的索引
	queries map[int64]CandidateQuery // 各单受控查重依据
	hits    map[int64]map[int64]bool // 原单到原档强命中集合
	people  map[int64]bool           // 全批强命中
	names   map[string]bool          // 全批姓名线索
}

// batchNameCandidates 按原号有序装入人员及现根，批量补入旧件状态和现行工作。
func batchNameCandidates(ctx context.Context, tx *ent.Tx, queries map[int64]CandidateQuery, at time.Time) (map[int64][]perstore.Candidate, error) {
	index := indexNameQueries(queries)
	if err := index.loadHits(ctx, tx); err != nil {
		return nil, err
	}
	return index.loadPeople(ctx, tx, at)
}

// loadPeople 在同一锁序下取得本批所有命中人员的档案和现状。
func (index nameMatchIndex) loadPeople(ctx context.Context, tx *ent.Tx, at time.Time) (map[int64][]perstore.Candidate, error) {
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(index.tenant), p.Or(p.IDIn(slices.Sorted(maps.Keys(index.people))...), p.DisplayNameIn(slices.Sorted(maps.Keys(index.names))...))).Order(p.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	// 全批共用现根和候选身份，强命中归属按各原单单独标记。
	roots, err := (CandidateQuery{Tenant: index.tenant}).roots(ctx, tx, people)
	if err != nil {
		return nil, err
	}
	rows, err := candidateRows(people, roots, nil)
	if err != nil {
		return nil, err
	}
	// 照片用途和现行工作也参与原单摘要，整批补齐后再拆组。
	if err = markNamePhotos(ctx, tx, &ent.HcmPerDocket{TenantID: index.tenant}, rows); err != nil {
		return nil, err
	}
	if err = (ProfileWorkQuery{Tenant: index.tenant, At: at}).nameWorks(ctx, tx, rows); err != nil {
		return nil, err
	}
	return index.groups(people, rows)
}

// indexNameQueries 原证件尾位兼容标记只作本次比较，不作为明细返回。
func indexNameQueries(queries map[int64]CandidateQuery) nameMatchIndex {
	x := nameMatchIndex{queries: queries, hits: map[int64]map[int64]bool{}, people: map[int64]bool{}, names: map[string]bool{}, markers: map[string][]int64{}}
	for doc, q := range queries {
		x.tenant = q.Tenant
		x.hits[doc] = map[int64]bool{}
		x.names[q.Name] = true
		for _, m := range q.markers() {
			x.markers[m] = append(x.markers[m], doc)
		}
	}
	return x
}

// loadHits 强命中只认实际采用的证件及未被纠错替换的历史核准标记。
func (x nameMatchIndex) loadHits(ctx context.Context, tx *ent.Tx) error {
	markers := slices.Sorted(maps.Keys(x.markers))
	rows, err := tx.HcmPerSecret.Query().Where(secret.TenantID(x.tenant), secret.Item("ID"), secret.MarkerIn(markers...), secret.PersonIDNotNil()).
		Select(secret.FieldID, secret.FieldPersonID, secret.FieldMarker).Order(secret.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if err = x.loadProfiles(ctx, tx, mapSecrets(rows)); err != nil {
		return err
	}
	// 历史归属还需核对证件种类，不能仅凭标记跨种类命中。
	history, err := tx.HcmPerIdentifier.Query().Where(id.TenantID(x.tenant), id.Kind("VERIFIED"), id.ReplacedByIsNil(), id.ValueKeyIn(markers...)).Order(id.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, v := range history {
		x.hit(v.ValueKey, v.Namespace, v.PersonID)
	}
	return nil
}

// loadProfiles 核实每个采用版本与原密文属于同一人，不能借另一证件的采用记录。
func (x nameMatchIndex) loadProfiles(ctx context.Context, tx *ent.Tx, secrets map[int64]*ent.HcmPerSecret) error {
	if len(secrets) == 0 {
		return nil
	}
	rows, err := tx.HcmPerProfile.Query().Where(profile.TenantID(x.tenant), profile.FieldCode("ID"), profile.SecretIDIn(slices.Sorted(maps.Keys(secrets))...)).
		Select(profile.FieldSecretID, profile.FieldPersonID).Order(profile.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	// 采用版本与密文持有人必须一致才算强命中。
	for _, v := range rows {
		if v.SecretID == nil {
			return roles.ErrConflict
		}
		src := secrets[*v.SecretID]
		if src == nil || src.Marker == nil || src.PersonID == nil || *src.PersonID != v.PersonID {
			return roles.ErrConflict
		}
		x.hit(*src.Marker, "", v.PersonID)
	}
	return nil
}

// hit 同一人多份核准记录只加入一次。
func (x nameMatchIndex) hit(marker, kind string, person int64) {
	for _, doc := range x.markers[marker] {
		if kind == "" || x.queries[doc].Document == kind {
			x.hits[doc][person] = true
			x.people[person] = true
		}
	}
}

// groups 保持原档主键顺序，禁止漏掉姓名不同但证件一致的归属。
func (x nameMatchIndex) groups(people []*ent.HcmPerPerson, rows []perstore.Candidate) (map[int64][]perstore.Candidate, error) {
	out := map[int64][]perstore.Candidate{}
	for doc, q := range x.queries {
		hits := x.hits[doc]
		// 每张原单只消费本单的证件命中，同时保留全体同名档案。
		for i, row := range rows {
			row.Strong = hits[row.ID]
			if row.Strong || people[i].DisplayName == q.Name {
				out[doc] = append(out[doc], row)
				delete(hits, row.ID)
			}
		}
		if len(hits) != 0 {
			return nil, roles.ErrConflict
		}
	}
	return out, nil
}
