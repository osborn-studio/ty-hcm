// 同名待办先按当前成员的任务批量预载，所有单据、办理链与授权只在本次事务内复用。
package directory

import (
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// openingQueueSource 名单适配器显式提供批量核权和解析能力，其他来源仍需逐份核准。
type openingQueueSource interface {
	data.NameViewGranter
	OpeningQueueQuery(data.SecretRepo, *ent.HcmPerDocket, []byte) (data.CandidateQuery, error)
	openingQueueScope(*approvalTicket) bool
}

// nameQueue 当前请求的工作集，按修订隔离不同原单的候选与授权。
type nameQueue struct {
	*workSession
	facts   data.NameQueueFacts          // 内建来源成批查重
	reviews map[int64]*ent.HcmPerReview  // 本人待核行
	groups  map[int64]*queueGroup        // 按修订组织的核对组
	stores  map[int64][]int64            // 候选档案实际范围
	main    map[int64]*ent.HcmPerSegment // 更正人每份在职工作的主店
}

// queueGroup 每个核对组只还原一次现行办理链及候选。
type queueGroup struct {
	*approvalTicket
	bind       nameSourceBinding            // 已注册的唯一来源
	rows       []*ent.HcmPerReview          // 同稿当前核对行
	query      data.CandidateQuery          // 当次查重条件
	set        perstore.CandidateSet        // 实际候选全集
	candidates map[int64]perstore.Candidate // 本组可投影的候选
	sources    []perstore.NameSource        // 本人当前完整来源
}

// load 逐批锁内读取，列表本身不会产生已打开核对资料的记录。
func (b *nameQueue) load(pools []*ent.HcmPerTaskPool) error {
	oa, ok := b.approvalViews.(OriginalAccess)
	if !ok || oa.Store.Keys == nil || b.me == nil {
		return ErrForbidden
	}
	oa.Store.Session = b.Actor
	b.facts = data.NameQueueFacts{Store: oa.Store, At: b.Now, Docs: map[int64]*ent.HcmPerDocket{}, Revs: map[int64]*ent.HcmRevision{}}
	b.groups = map[int64]*queueGroup{}
	if err := b.loadReviews(pools); err != nil || len(b.groups) == 0 {
		return err
	}
	// 当前修订先定位来源，之后再读取候选资料。
	if err := b.loadDockets(oa); err != nil {
		return err
	}
	if err := b.facts.Load(b.ctx, b.Tx); err != nil {
		return err
	}
	if err := b.loadStores(); err != nil {
		return err
	}
	return b.rebuild()
}

// loadReviews 先按任务编号定位本人的未决组，再一次读取各修订全部仍有效的候选行。
func (b *nameQueue) loadReviews(pools []*ent.HcmPerTaskPool) error {
	var ids []int64
	for _, p := range pools {
		ids = append(ids, *p.ReviewID)
	}
	rows, err := b.nameRows().Where(r.IDIn(ids...), r.State("PENDING")).All(b.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	b.reviews = map[int64]*ent.HcmPerReview{}
	for _, v := range rows {
		b.reviews[v.ID] = v
		b.groups[v.RevisionID] = &queueGroup{}
	}
	return b.activeRows()
}

// activeRows 旧组不得拼入本代。
func (b *nameQueue) activeRows() error {
	all, err := b.nameRows().Where(r.RevisionIDIn(slices.Collect(maps.Keys(b.groups))...), r.StateNEQ("INVALID")).Order(r.ByID()).All(b.ctx)
	if err != nil {
		return err
	}
	for _, v := range all {
		g := b.groups[v.RevisionID]
		g.rows = append(g.rows, v)
	}
	return nil
}

// nameRows 所有核对记录均限定于当前选择的企业、账套和同名用途。
func (b *nameQueue) nameRows() *ent.HcmPerReviewQuery {
	return b.Tx.HcmPerReview.Query().Where(r.TenantID(int64(b.Actor.TenantID)), r.BookID(b.Actor.BookID), r.Kind("NAME"))
}

// loadDockets 未注册、来源歧义或非本账套的原单不参与展示。
func (b *nameQueue) loadDockets(oa OriginalAccess) error {
	tenant, book := int64(b.Actor.TenantID), b.Actor.BookID
	ids := slices.Collect(maps.Keys(b.groups))
	rows, err := b.Tx.HcmPerDocket.Query().Where(d.TenantID(tenant), d.BookID(book), d.RevisionIDIn(ids...)).All(b.ctx)
	if err != nil {
		return err
	}
	byRev := map[int64][]*ent.HcmPerDocket{}
	for _, v := range rows {
		byRev[v.RevisionID] = append(byRev[v.RevisionID], v)
	}
	var cases []int64
	// 与详情共用唯一来源选择，不按修订的首行猜类别。
	for id, docs := range byRev {
		src, doc, e := data.SelectNameSource(docs)
		if e == nil {
			b.groups[id].bind = nameSourceBinding{Source: src, Docket: doc, Access: oa}
			cases = append(cases, doc.CaseID)
		}
	}
	return b.loadCases(cases, ids)
}

// loadCases 按原单和当前修订定位，历史修订即使有未关闭池也不能重新展示。
func (b *nameQueue) loadCases(cases, ids []int64) error {
	tenant, book := int64(b.Actor.TenantID), b.Actor.BookID
	rows, err := b.Tx.HcmCase.Query().Where(c.TenantID(tenant), c.BookID(book), c.BusinessCode("PER"), c.IDIn(cases...)).All(b.ctx)
	if err != nil {
		return err
	}
	roots := map[int64]*ent.HcmCase{}
	for _, v := range rows {
		roots[v.ID] = v
	}
	owners, err := b.loadCaseOwners(roots, false)
	if err != nil {
		return err
	}
	// 修订载荷和办理身份必须来自同一企业、账套。
	revs, err := b.Tx.HcmRevision.Query().Where(rev.TenantID(tenant), rev.BookID(book), rev.IDIn(ids...)).All(b.ctx)
	if err != nil {
		return err
	}
	return b.tickets(revs, roots, owners)
}

// tickets 仅将当前版本纳入批次，回避链和别名按当前企业一次读取。
func (b *nameQueue) tickets(revs []*ent.HcmRevision, roots map[int64]*ent.HcmCase, owners map[int64]*caseOwners) error {
	aliases, err := b.approvalAliases()
	if err != nil {
		return err
	}
	entries := map[int64]*ticket{}
	for _, v := range revs {
		g, root, o := b.groups[v.ID], roots[v.CaseID], owners[v.CaseID]
		if root == nil || o == nil || g.bind.Docket == nil || g.bind.Docket.ID != o.docket.ID || root.CurrentNo != v.RevisionNo {
			continue
		}
		// 仅当前稿需要查询现任办理任务，历史池保持不可见。
		b.addTicket(g, &ticket{workSession: b.workSession, record: root, row: v}, o, aliases)
		if o.docket.Kind == "ENTRY" {
			entries[v.ID] = g.ticket
		}
	}
	if len(entries) == 0 {
		return nil
	}
	return b.attach(slices.Collect(maps.Keys(entries)), entries)
}

// addTicket 内建来源成批查重，其他注册来源独立还原候选及授权。
func (b *nameQueue) addTicket(g *queueGroup, t *ticket, o *caseOwners, aliases map[string]string) {
	g.approvalTicket = &approvalTicket{ticket: t, owners: o, aliases: aliases}
	b.facts.Revs[t.row.ID] = t.row
	if source, ok := g.bind.Source.(openingQueueSource); ok && o.docket.Kind == "REVIEW" {
		b.facts.Opening = source.OpeningQueueQuery
		b.facts.Docs[t.row.ID] = o.docket
	}
	if o.docket.Kind == "ENTRY" || o.docket.Kind == "IDENTITY" {
		b.facts.Docs[t.row.ID] = o.docket
	}
}
