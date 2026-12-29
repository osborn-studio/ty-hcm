// 核对池与当前工作按整批修订读取，不在逐单核权中查询。
package directory

import (
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"slices"
	"strconv"
)

// joinReviewPool 原池已关闭或跨代时不再提供可用来源。
func joinReviewPool(q *sql.Selector) {
	p := sql.Table(pool.Table)
	q.LeftJoin(p).On(q.C(r.FieldID), p.C(pool.FieldReviewID)).On(q.C(r.FieldGeneration), p.C(pool.FieldGeneration)).
		On(q.C(r.FieldTenantID), p.C(pool.FieldTenantID)).On(q.C(r.FieldBookID), p.C(pool.FieldBookID)).OnP(sql.IsNull(p.C(pool.FieldClosedAt)))
	for _, col := range []string{pool.FieldID, pool.FieldMemberID, pool.FieldBindingID, pool.FieldActorKey, pool.FieldPrincipalKey, pool.FieldSourceKey, pool.FieldBasisDigest} {
		q.AppendSelectAs(p.C(col), "active_"+col)
	}
}

// poolValue 左连接缺少来源时按零值处理。
func poolValue[T any](row *ent.HcmPerReview, col string) T {
	v, _ := row.Value("active_" + col)
	out, _ := v.(T)
	return out
}

// addReviewPool 多份工作不能重复计算同一个来源。
func (g *reviewSet) addReviewPool(row *ent.HcmPerReview) {
	id := poolValue[int64](row, pool.FieldID)
	if id == 0 || slices.ContainsFunc(g.pools, func(p *ent.HcmPerTaskPool) bool { return p.ID == id }) {
		return
	}
	p := &ent.HcmPerTaskPool{ID: id, ReviewID: &row.ID, Generation: row.Generation, ActorKey: poolValue[string](row, pool.FieldActorKey),
		MemberID: poolValue[int64](row, pool.FieldMemberID), BindingID: poolValue[int64](row, pool.FieldBindingID),
		SourceKey: poolValue[string](row, pool.FieldSourceKey), BasisDigest: poolValue[string](row, pool.FieldBasisDigest)}
	if k := poolValue[string](row, pool.FieldPrincipalKey); k != "" {
		p.PrincipalKey = &k
	}
	g.pools = append(g.pools, p)
}

// reviewJobs 复用换卡工作台的原账套业务日、已合并人员和离职截止判定。
func (x *workSession) reviewJobs(groups []*reviewSet) error {
	var ids []int64
	for _, g := range groups {
		if id := g.reviewPerson(); id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	batch := &cardBatch{ProfileSession: &ProfileSession{x: x}}
	jobs, err := batch.cardJobs(ids)
	if err != nil {
		return err
	}
	// 工作变化会影响处置人覆盖范围，也会影响原池是否仍有效。
	for _, g := range groups {
		g.addJobs(jobs[g.reviewPerson()])
	}
	return nil
}

// reviewPerson 名单新建人员尚无现职，不凭原件猜测同人。
func (g *reviewSet) reviewPerson() int64 {
	if g.owners.docket.Kind == "REVIEW" {
		return g.opening.Person
	}
	if g.kind == "CARD" || g.owners.docket.Kind == "IDENTITY" {
		return valueOf(g.owners.docket.PersonID)
	}
	return 0
}

// addJobs 本账套处置人不能靠同号门店取得其他账套的受阻单。
func (g *reviewSet) addJobs(jobs []ProfileWork) {
	g.works = jobs
	for _, job := range jobs {
		store, err := strconv.ParseInt(job.Store, 10, 64)
		if err != nil || job.Use.Book != g.Actor.BookID {
			store = 0
		}
		if !slices.Contains(g.stores, store) {
			g.stores = append(g.stores, store)
		}
	}
}

// liveCard 已批委托与实际授权来源均在原工作集合内重新校验。
func (g *reviewSet) liveCard(m *scopeproof.Colleague, p *ent.HcmPerTaskPool) bool {
	s := ProfileSession{x: g.workSession, cardMaker: g.rows[0].ActorKey}
	q := profileGrantQuery{action: "checkCard", subject: g.owners.docket.SubjectKey, works: g.works, fields: cardCheckFields()}
	grants := s.delegatedGrants(m, s.directGrants(m, q), q)
	parties := CardParties{ticket: g.approvalTicket, excluded: g.excluded}
	_, err := parties.chooseCardSource([]*ent.HcmPerTaskPool{p}, grants, g.works)
	return err == nil
}
