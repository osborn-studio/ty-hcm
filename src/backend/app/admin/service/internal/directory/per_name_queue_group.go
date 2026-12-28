// 待办列表复核整组，但只能投影单个候选。门店、主职和历史经办按所属对象分别索引。
package directory

import (
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// loadStores 一次装入在办登记、在职主店和更正人各工作原账套的主职段。
func (b *nameQueue) loadStores() error {
	zone, err := time.LoadLocation(b.team.Book.TimeZone)
	if err != nil {
		return err
	}
	now := b.Now.In(zone)
	tenant := int64(b.Actor.TenantID)
	scope := perstore.CandidateScope{Tenant: tenant, Day: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), InProgress: CandidateDockets(b.ctx, b.Tx, tenant)}
	// 同根候选和别名都参与在办门店核验。
	for _, group := range b.facts.Groups {
		for _, v := range group {
			scope.People = append(scope.People, v.ID, v.Root)
		}
	}
	if len(scope.People) == 0 {
		return nil
	}
	if err = scope.Load(b.ctx, b.Tx); err != nil {
		return err
	}
	b.stores = scope.ByPerson
	// 更正本人所在的全部门店另取本人工作的业务日期。
	return b.profileSegments()
}

// profileSegments 只对更正本人计算原账套日的主职，不用无关候选的工作代替。
func (b *nameQueue) profileSegments() error {
	ids := map[int64]bool{}
	for _, q := range b.facts.Queries {
		for _, id := range b.facts.WorkIDs[q.ExcludeRoot] {
			ids[id] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var err error
	uses := slices.DeleteFunc(b.facts.Uses, func(u data.ProfileUse) bool { return !ids[u.Work] })
	b.main, err = (&ProfileSession{x: b.workSession}).mainSegments(uses, b.Now)
	return err
}

// rebuild 内建来源复用批量结果，扩展来源使用登记的查重和候选重建规则。
func (b *nameQueue) rebuild() error {
	var others []int64
	for id, g := range b.groups {
		if g.approvalTicket == nil || len(g.rows) == 0 {
			continue
		}
		// 扩展来源须独立还原当前组。
		if b.facts.Docs[id] != nil {
			b.prepareGroup(g)
		} else if g.loadSource() == nil {
			for _, v := range g.set.Rows {
				others = append(others, v.ID)
			}
		}
	}
	return b.indexGroups(others)
}

// indexGroups 授权历史段在本次请求内共用，不纳入原单冻结摘要。
func (b *nameQueue) indexGroups(others []int64) error {
	if err := b.queuePeriods(); err != nil {
		return err
	}
	for _, g := range b.groups {
		if g.approvalTicket != nil && len(g.rows) > 0 {
			g.indexCandidates()
		}
	}
	return b.externalPeople(others)
}

// externalPeople 登记来源同样按本企业原档号批量取姓名和工号。
func (b *nameQueue) externalPeople(others []int64) error {
	if len(others) == 0 {
		return nil
	}
	rows, err := b.Tx.HcmPerPerson.Query().Where(p.TenantID(int64(b.Actor.TenantID)), p.IDIn(others...)).All(b.ctx)
	if err != nil {
		return err
	}
	if b.facts.People == nil {
		b.facts.People = map[int64]*ent.HcmPerPerson{}
	}
	for _, v := range rows {
		b.facts.People[v.ID] = v
	}
	return nil
}

// loadSource 启用名单等扩展来源按修订重建一次，不按派到的池行重复构造。
func (g *queueGroup) loadSource() error {
	query, set, err := g.loadNameGroup(g.bind, g.rows[0])
	if err != nil {
		return err
	}
	g.query, g.set = query, set
	return nil
}

// prepareGroup 冻结摘要只含办理人，原单本人单独参与回避。
func (b *nameQueue) prepareGroup(g *queueGroup) {
	d := g.bind.Docket
	handler, ok := g.currentHandler()
	if !ok || len(b.facts.Groups[d.RevisionID]) == 0 {
		return
	}
	chain := append(slices.Collect(maps.Keys(g.owners.people)), handler.PersonKey)
	g.query = b.facts.Queries[d.RevisionID]
	g.set = perstore.FreezeNameGroup(d, b.facts.Groups[d.RevisionID], chain, g.aliases)
	o := *g.owners
	o.people = maps.Clone(o.people)
	o.people[d.SubjectKey] = true
	g.owners = &o
	// 当前版本、原登记和来源类型必须一致。
	stores, ok := b.groupStores(g)
	if ok {
		g.sources = g.scopedNameSources(b.me, stores)
	}
}

// groupStores 入职核验原受理模式，姓名更正逐工作加入本人主店并要求仍待批。
func (b *nameQueue) groupStores(g *queueGroup) ([]int64, bool) {
	d := g.bind.Docket
	var stores []int64
	for _, v := range g.set.Rows {
		stores = append(stores, b.stores[v.ID]...)
		stores = append(stores, b.stores[v.Root]...)
	}
	if d.Kind == "ENTRY" {
		return stores, g.validEntry()
	}
	if source, ok := g.bind.Source.(openingQueueSource); ok && d.Kind == "REVIEW" {
		g.setDispatchBody(d, g.owners.assigned[d.OwnerBindingID].PersonKey)
		return stores, source.openingQueueScope(g.approvalTicket)
	}
	return b.profileScope(g, stores)
}

// profileScope 资料更正按原单当前经办和在职主店核权，不借用入职录入资格。
func (b *nameQueue) profileScope(g *queueGroup, stores []int64) ([]int64, bool) {
	d := g.bind.Docket
	person := derefID(d.PersonID)
	if g.row.ApprovalState != "PENDING" || len(b.facts.WorkIDs[person]) == 0 {
		return nil, false
	}
	for _, id := range b.facts.WorkIDs[person] {
		if b.main[id] == nil || b.main[id].OrgID <= 0 {
			return nil, false
		}
		stores = append(stores, b.main[id].OrgID)
	}
	g.setDispatchBody(d, g.owners.assigned[d.OwnerBindingID].PersonKey)
	return stores, true
}

// validEntry 单笔与批量核对均按原单本店及当前办理池判定。
func (g *queueGroup) validEntry() bool {
	d := g.bind.Docket
	return g.row.FormKey == "entry" && g.row.FormVersion == "1" && g.decode() && g.bindPool(d) == nil && g.pool != nil &&
		g.sourceKind() == "ENTRY" && g.entryStore(g.body.Object) == g.body.Store && g.matchesDocket(d)
}

// indexCandidates 同一冻结组必须与当前行逐一相符；权限不可改变摘要，照片状态不可从页面恢复。
func (g *queueGroup) indexCandidates() {
	digest := g.set.Digest()
	if digest == "" || len(g.set.Rows) != len(g.rows) || g.query.Tenant != g.set.Tenant {
		return
	}
	byID := map[int64]perstore.Candidate{}
	for i, v := range g.set.Rows {
		g.set.Rows[i].Visible = true
		v.Visible = true
		byID[v.ID] = v
	}
	// 等长不能代替身份相符，同一候选不能占两个核对行。
	seen := map[int64]bool{}
	for _, r := range g.rows {
		id := derefID(r.CandidateID)
		if id == 0 || seen[id] || byID[id].ID != id || derefID(r.MatchEpoch) != g.set.Epoch || derefString(r.SetDigest) != digest || derefString(r.PhotoState) != byID[id].Photo {
			return
		}
		seen[id] = true
	}
	g.candidates = byID
}
