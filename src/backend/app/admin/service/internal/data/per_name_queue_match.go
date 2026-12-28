// 待办按当前姓名和证件标记批量重建候选，强命中、换根或换版后原组不可见。
package data

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	profile "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// queueMatches 证件标记只用于服务端重查强命中，未采用的资料不能产生归属。
type queueMatches struct {
	adopted  map[string][]int64                 // 所有正式采用过的证件版本
	verified map[string][]*ent.HcmPerIdentifier // 未被纠正的正式标识
}

// match 先查证件归属，随后一次锁定姓名匹配和可信证件命中的人员。
func (b *NameQueueFacts) match(ctx context.Context, tx *ent.Tx) error {
	if len(b.Queries) == 0 {
		return nil
	}
	var markers []string
	for _, q := range b.Queries {
		markers = append(markers, q.markers()...)
	}
	m := queueMatches{map[string][]int64{}, map[string][]*ent.HcmPerIdentifier{}}
	if err := m.documents(ctx, tx, b.Store.Keys.tenant, markers); err != nil {
		return err
	}
	// 送审时每一单都必须取得受控查重条件。
	hits := m.hits(b.Queries)
	if b.refresh && len(hits) != len(b.Queries) {
		return roles.ErrConflict
	}
	return b.matchPeople(ctx, tx, hits)
}

// matchPeople 可信标记命中不能因姓名不一致漏掉。
func (b *NameQueueFacts) matchPeople(ctx context.Context, tx *ent.Tx, hits map[int64]map[int64]bool) error {
	var names []string
	var ids []int64
	for rev, owners := range hits {
		names = append(names, b.Queries[rev].Name)
		ids = append(ids, slices.Collect(maps.Keys(owners))...)
	}
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(b.Store.Keys.tenant), p.Or(p.DisplayNameIn(names...), p.IDIn(ids...))).Order(p.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	return b.families(ctx, tx, rows, hits)
}

// documents 保留已清除证件的匹配能力，不打开密文。
func (m queueMatches) documents(ctx context.Context, tx *ent.Tx, tenant int64, markers []string) error {
	rows, err := tx.HcmPerSecret.Query().Where(secret.TenantID(tenant), secret.Item("ID"), secret.MarkerIn(markers...), secret.PersonIDNotNil()).
		Select(secret.FieldID, secret.FieldMarker, secret.FieldPersonID).Order(secret.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if err = m.versions(ctx, tx, tenant, mapSecrets(rows)); err != nil {
		return err
	}
	// 证件种类必须与当前来源一致。
	ids, err := tx.HcmPerIdentifier.Query().Where(id.TenantID(tenant), id.Kind("VERIFIED"), id.ReplacedByIsNil(), id.ValueKeyIn(markers...)).Order(id.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, r := range ids {
		m.verified[r.ValueKey] = append(m.verified[r.ValueKey], r)
	}
	return nil
}

// versions 只认实际采用过的版本，挂错人员的引用不能继续。
func (m queueMatches) versions(ctx context.Context, tx *ent.Tx, tenant int64, values map[int64]*ent.HcmPerSecret) error {
	rows, err := tx.HcmPerProfile.Query().Where(profile.TenantID(tenant), profile.FieldCode("ID"), profile.SecretIDIn(slices.Collect(maps.Keys(values))...)).
		Select(profile.FieldSecretID, profile.FieldPersonID).Order(profile.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		if v.SecretID == nil {
			return roles.ErrConflict
		}
		// 挂错原档也不能当作未命中。
		sec := values[*v.SecretID]
		if sec == nil || sec.PersonID == nil || sec.Marker == nil || *sec.PersonID != v.PersonID {
			return roles.ErrConflict
		}
		m.adopted[*sec.Marker] = append(m.adopted[*sec.Marker], v.PersonID)
	}
	return nil
}

// hits 每个修订独立判断实际命中，不能借用同批另一稿的证件归属。
func (m queueMatches) hits(queries map[int64]CandidateQuery) map[int64]map[int64]bool {
	out := map[int64]map[int64]bool{}
	for rev, q := range queries {
		if q.ExcludeRoot > 0 {
			q.Document = m.document(q)
			queries[rev] = q
		}
		if q.Document == "" || !digestOK(q.Marker) {
			continue
		}
		out[rev] = m.owners(q)
	}
	return out
}

// owners 历史采用版本及相同证件种类的核准标识均产生强命中。
func (m queueMatches) owners(q CandidateQuery) map[int64]bool {
	owners := map[int64]bool{}
	for _, marker := range q.markers() {
		for _, person := range m.adopted[marker] {
			owners[person] = true
		}
		for _, v := range m.verified[marker] {
			if v.Namespace == q.Document {
				owners[v.PersonID] = true
			}
		}
	}
	return owners
}

// document 姓名更正本人对应的证件标记在有效标识中必须唯一。
func (m queueMatches) document(q CandidateQuery) string {
	var ns []string
	for _, v := range m.verified[q.Marker] {
		if v.PersonID == q.ExcludeRoot {
			ns = append(ns, v.Namespace)
		}
	}
	if len(ns) != 1 {
		return ""
	}
	return ns[0]
}

// families 全批只补查一次根、工作与原件状态，然后按修订恢复各自的候选集。
func (b *NameQueueFacts) families(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerPerson, hits map[int64]map[int64]bool) error {
	if len(rows) == 0 {
		return b.distribute(nil, hits)
	}
	q := CandidateQuery{Tenant: b.Store.Keys.tenant}
	roots, err := q.roots(ctx, tx, rows)
	if err != nil {
		return err
	}
	// 根和原档案都保留，展示只取被派到的原档案。
	b.People = roots
	cands, err := candidateRows(rows, roots, map[int64]bool{})
	if err != nil {
		return err
	}
	if err = b.details(ctx, tx, rows, cands); err != nil {
		return err
	}
	return b.distribute(cands, hits)
}

// distribute 仅用本稿命中集复核归属，不能把其他稿的候选加入本稿。
func (b *NameQueueFacts) distribute(cands []perstore.Candidate, hits map[int64]map[int64]bool) error {
	for rev, owners := range hits {
		if b.refresh {
			if err := b.refreshGroup(rev, cands, owners); err != nil {
				return err
			}
			continue
		}
		b.groupsFor(rev, cands, owners)
	}
	return nil
}

// details 姓名、工作、照片均来自本次事务。资料更正本人仍需按在职工作另核范围。
func (b *NameQueueFacts) details(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerPerson, cands []perstore.Candidate) error {
	q := ProfileWorkQuery{Tenant: b.Store.Keys.tenant, At: b.At}
	uses, err := q.nameWorkBatch(ctx, tx, cands)
	if err != nil {
		return err
	}
	b.Uses = uses
	b.WorkIDs = map[int64][]int64{}
	for _, v := range cands {
		b.WorkIDs[v.Root] = v.Works
	}
	// 只核实原件状态，列表不发放原件访问凭证。
	copies, err := loadNameCopyBatch(ctx, tx, &ent.HcmPerDocket{TenantID: q.Tenant}, rows)
	if err != nil {
		return err
	}
	markDispatchPhotos(cands, copies)
	return nil
}

// groupsFor 重算姓名集合，核准证件命中除已核实本人及别名外均阻断核对。
func (b *NameQueueFacts) groupsFor(rev int64, cands []perstore.Candidate, hits map[int64]bool) {
	q := b.Queries[rev]
	var group []perstore.Candidate
	for _, v := range cands {
		if v.ID == q.ExcludeRoot || v.Root == q.ExcludeRoot || openingSelf(b.Docs[rev], v) {
			delete(hits, v.ID)
			continue
		}
		if b.People[v.ID].DisplayName == q.Name {
			v.Visible = true
			group = append(group, v)
		}
	}
	// 悬空的证件归属也必须阻断。
	if len(hits) == 0 {
		b.Groups[rev] = group
	}
}

// openingSelf 名单只排除本行本人及合并到本人的旧号。
func openingSelf(d *ent.HcmPerDocket, v perstore.Candidate) bool {
	return d.Kind == "REVIEW" && (v.Owner == d.SubjectKey || v.Person == d.SubjectKey)
}
