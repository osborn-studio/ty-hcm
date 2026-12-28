// 同名待办列表只投影本次事务仍具备完整独立资格的本人任务，不取原件。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// nameTaskPage 每条真实来源都独立复验，获准后再按任务去重。
func (x *workSession) nameTaskPage(rows []*ent.HcmPerTaskPool) (*api.NameTaskPage, error) {
	page := &api.NameTaskPage{}
	if len(rows) == 0 {
		return page, nil
	}
	b := nameQueue{workSession: x}
	if err := b.load(rows); err != nil {
		return nil, err
	}
	// 先核权再去重，避免排在前面的失效来源遮挡仍有效的来源。
	for _, p := range rows {
		if task := b.visibleTask(p); task != nil {
			page.Items = append(page.Items, task)
			delete(b.reviews, task.ReviewId)
		}
	}
	return page, nil
}

// visibleTask 代次、当前自然人和绑定均不得借用同一成员的既往指派。
func (b *nameQueue) visibleTask(p *ent.HcmPerTaskPool) *api.NameTask {
	r := b.reviews[*p.ReviewID]
	if r == nil || r.CandidateID == nil || p.Generation != r.Generation || p.BindingID != b.me.BindingID || p.ActorKey != b.me.Person {
		return nil
	}
	g := b.groups[r.RevisionID]
	person := b.facts.People[*r.CandidateID]
	cand := g.candidates[*r.CandidateID]
	if person == nil || cand.ID == 0 || person.Version != cand.Version || person.PersonKey != cand.Person {
		return nil
	}
	// 核对使用现行组的全部回避对象，最终展示限本候选。
	q := b.buildNameReview(nameReviewBuild{p: p, r: r, bind: g.bind, query: g.query, built: g.set, cand: cand}).Review
	if !q.Source.MatchesPool(p, r.TenantID, q.claim()) || !g.allowed(q, r) {
		return nil
	}
	return projectNameTask(r, g.bind.Docket, person)
}

// allowed 逐项验证核对人、回避链、真实来源与整组；无可选授权能力的来源拒绝。
func (g *queueGroup) allowed(q NameReview, r *ent.HcmPerReview) bool {
	d, s := g.bind.Docket, g.set
	if s.Tenant != d.TenantID || s.Book != d.BookID || s.Revision != r.RevisionID || q.current(g.approvalTicket) != nil || !q.aliasesCurrent(g.approvalTicket) || q.Command.CanViewName() != nil {
		return false
	}
	v := per.ViewRoute{Tenant: s.Tenant, Book: s.Book, Case: d.CaseID, Revision: s.Revision, OwnerEpoch: d.OwnerEpoch, User: int64(g.Actor.UserID),
		Binding: q.Operator.Binding, Purpose: "NAME", Review: r.ID, Generation: r.Generation, Pool: q.Source.Pool}
	_, batch := g.bind.Source.(openingQueueSource)
	if d.Kind == "ENTRY" || d.Kind == "IDENTITY" || d.Kind == "REVIEW" && batch {
		grant, err := g.nameGrantFrom(q, v, g.sources)
		return err == nil && grant.Valid(v) && grant.Member == q.Command.Check.Grant.Member
	}
	in := data.NameSourceInput{Review: r, Docket: d, Store: g.bind.Access.Store, At: g.Now, Command: q.Command}
	grant, err := in.SourceGrant(g.ctx, g.Tx, g.bind.Source, v)
	return err == nil && !grant.Delegated
}
