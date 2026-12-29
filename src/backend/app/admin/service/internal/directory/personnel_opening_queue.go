// 按已核门店成批加载启用修订、原行和候选，任何无权组在计数前剔除。
package directory

import (
	"encoding/json"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"

	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// load 预先缩小范围，不在循环里读取修订。
func (p *openingPage) load() error {
	stores := p.access.openingStores(p.action)
	if len(stores) == 0 {
		return roles.ErrForbidden
	}
	stage, state := "REVIEW", "PENDING"
	if p.inPage.Returned {
		stage, state = "RETURNED", "RETURNED"
	}
	// 授权后的账套和门店共同限制核对单。
	q := p.lookup
	docs, err := p.Tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.OrgIDIn(slices.Collect(maps.Values(stores))...), d.Kind("REVIEW"), d.Stage(stage)).Order(ent.Desc(d.FieldID)).All(p.ctx)
	if err != nil {
		return err
	}
	// 跳过非启用核对件和当前人应回避的组。
	ids, items := p.candidates(docs, stores)
	if err = p.loadItems(ids, items, state); err != nil {
		return err
	}
	return p.filter(ids, items)
}

// candidates 从冻结载荷取回原件定位，名单版本不能替代授权。
func (p *openingPage) candidates(docs []*ent.HcmPerDocket, stores map[string]int64) ([]int64, map[int64]*openingItem) {
	var ids []int64
	items := map[int64]*openingItem{}
	for _, doc := range docs {
		v := &openingItem{doc: doc}
		if json.Unmarshal(doc.Form, &v.f) != nil || v.f.Ref.ID <= 0 || !p.independent(v) || !v.f.covered(stores, doc.OrgID) {
			continue
		}
		// 单人原协议无整表凭据，用本次核准版独立分组。
		if v.f.Batch == "" {
			v.f.Batch = v.f.Facts
		}
		if key := p.inPage.BatchKey; key != "" && key != v.f.Batch {
			continue
		}
		ids = append(ids, doc.RevisionID)
		items[doc.RevisionID] = v
	}
	return ids, items
}

// independent 原提交人仅能改退回件，核对禁止本人和原经办。
func (p *openingPage) independent(v *openingItem) bool {
	if p.inPage.Returned {
		return v.f.Actor == p.access.q.Actor && p.binding == v.f.Binding && v.f.User == p.Actor.UserID
	}
	return p.independentChecker(v.f)
}

// independentChecker 同一提交者换账号或核对本人，均不能读原件。
func (x *openingSession) independentChecker(f openingFrozen) bool {
	a := per.ActionAuthority{Root: x.access.q.Actor}
	return f.Binding != x.binding && a.Independent([]string{f.Actor, f.Subject})
}

// loadItems 原行与修订必须来自本账套和同一办理阶段。
func (p *openingPage) loadItems(ids []int64, items map[int64]*openingItem, state string) error {
	if len(ids) == 0 {
		return nil
	}
	q := p.lookup
	revisions, err := p.Tx.HcmRevision.Query().Where(rev.TenantID(q.Tenant), rev.BookID(q.Book), rev.IDIn(ids...), rev.ApprovalState(state)).All(p.ctx)
	if err != nil {
		return err
	}
	for _, v := range revisions {
		items[v.ID].rev = v
	}
	return p.loadLines(ids, items, state)
}

// loadLines 同次读取全部业务行，按原件顺序交付。
func (p *openingPage) loadLines(ids []int64, items map[int64]*openingItem, state string) error {
	q := p.lookup
	lines, err := p.Tx.HcmPerImportLine.Query().Where(l.TenantID(q.Tenant), l.BookID(q.Book), l.RevisionIDIn(ids...), l.State(state)).Order(l.ByRowNo()).All(p.ctx)
	if err != nil {
		return err
	}
	// 先按修订归集，后批量取资料版。
	var companies []string
	for _, line := range lines {
		v := items[*line.RevisionID]
		v.lines = append(v.lines, line)
		companies = append(companies, line.CompanyKey)
	}
	if len(companies) == 0 {
		return nil
	}
	p.fields, err = perstore.LoadFieldVersions(p.ctx, p.Tx.Client(), q.Tenant, companies)
	return err
}

// filter 按当前自然人、在册门店和资料版重新计算可见名单。
func (p *openingPage) filter(ids []int64, items map[int64]*openingItem) error {
	blocked, err := p.blocked(ids, items)
	if err != nil {
		return err
	}
	var basis []any
	for _, id := range ids {
		v := items[id]
		if !v.valid() || blocked[id] {
			continue
		}
		// 所有公司都能查看才呈现一个完整人组。
		versions := p.versions(v)
		if len(versions) != len(v.lines) {
			continue
		}
		p.people = append(p.people, v)
		basis = append(basis, []any{id, v.rev.Version, v.same, versions})
	}
	p.markOpeningNames()
	p.version = orgDigest(p.binding, p.inPage.BatchKey, p.action, p.store, basis)
	return nil
}

// versions 每行核对基础姓名与工号，单项敏感字段稍后另验。
func (p *openingPage) versions(v *openingItem) [][2]int64 {
	var out [][2]int64
	for i, line := range v.lines {
		f, ok := p.fields.Resolve(line.CompanyKey, v.storeAt(i))
		if ok && f.Matrix.Allows("handle", "name", false) && f.Matrix.Allows("handle", "staffNo", false) {
			out = append(out, [2]int64{f.Company, f.Store})
		}
	}
	return out
}

// blocked 同名候选与在册员工均按独立人员根回避。
func (p *openingPage) blocked(ids []int64, items map[int64]*openingItem) (map[int64]bool, error) {
	denied := map[int64]bool{}
	if len(ids) == 0 {
		return denied, nil
	}
	q := p.lookup
	names, err := p.Tx.HcmPerReview.Query().Where(r.TenantID(q.Tenant), r.BookID(q.Book), r.Kind("NAME"), r.RevisionIDIn(ids...), r.CandidateIDNotNil()).All(p.ctx)
	if err != nil {
		return nil, err
	}
	// 对当前申请人与同名候选的历史别名整组回避。
	roots, err := p.actorRoots()
	if err != nil {
		return nil, err
	}
	p.excludeCandidates(names, items, roots, denied)
	return denied, p.excludeWorks(items, denied, roots)
}

// excludeCandidates 仅当前代的同名候选影响核对资格。
func (p *openingPage) excludeCandidates(names []*ent.HcmPerReview, items map[int64]*openingItem, roots, denied map[int64]bool) {
	for _, row := range names {
		v := items[row.RevisionID]
		if row.MatchEpoch == nil || *row.MatchEpoch != v.doc.MatchEpoch {
			continue
		}
		v.same = true
		if !p.inPage.Returned && roots[*row.CandidateID] {
			denied[row.RevisionID] = true
		}
	}

}

// markOpeningNames 先筛选全部可查看的人组再标同名，不提示其他门店被隐藏的人。
func (p *openingPage) markOpeningNames() {
	byBatch := map[string]map[int]*openingItem{}
	for _, v := range p.people {
		f := v.f
		if f.NameGroup == 0 {
			continue
		}
		if byBatch[f.Batch] == nil {
			byBatch[f.Batch] = map[int]*openingItem{}
		}
		// 同一批文件内同名标记须在分页前关联。
		if first := byBatch[f.Batch][f.NameGroup]; first != nil {
			first.same, v.same = true, true
		} else {
			byBatch[f.Batch][f.NameGroup] = v
		}
	}
}
