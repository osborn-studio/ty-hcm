// 复用同名组批次核实转办提示，不向经办人返回冲突门店。
package directory

import (
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"time"
)

// mayTransfer 已经办过的人及本人不得给自己换经办。
func (p *pageTicket) mayTransfer() bool {
	t := p.t
	return t.me != nil && !t.currentOwner() && !t.owners.excluded(t.me.Person, t.aliases) && t.permit(t.me, "takeover", "takeover", t.Value.State)
}

// transferView 专门处置人只在确需转办时获得最小行。
func (p *pageTicket) transferView() bool {
	if (p.doc.Kind != "ENTRY" && p.doc.Kind != "MOVE") || !p.mayTransfer() {
		return false
	}
	p.duty, p.home = "takeover", true
	return true
}

// joinCandidateStores 仅在原有核验行读取内关联候选的在职门店和未完成登记。
func (x *workSession) joinCandidateStores(q *sql.Selector) {
	day := x.Now
	if loc, err := time.LoadLocation(x.team.Book.TimeZone); err == nil {
		day = x.Now.In(loc)
	}
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	jobs, posts, docs := sql.Table(e.Table), sql.Table(s.Table), sql.Table(d.Table)
	// 两层任职日期均为半开区间。
	q.LeftJoin(jobs).OnP(sql.And(sql.ColumnsEQ(jobs.C(e.FieldPersonID), q.C(r.FieldCandidateID)), sql.ColumnsEQ(jobs.C(e.FieldTenantID), q.C(r.FieldTenantID)), activeCandidateDay(jobs, day)))
	q.LeftJoin(posts).OnP(sql.And(sql.ColumnsEQ(posts.C(s.FieldEmploymentID), jobs.C(e.FieldID)), sql.IsNull(posts.C(s.FieldReplacedBy)), sql.EQ(posts.C(s.FieldKind), "PRIMARY"), activeCandidateDay(posts, day)))
	q.LeftJoin(docs).OnP(sql.And(sql.ColumnsEQ(docs.C(d.FieldPersonID), q.C(r.FieldCandidateID)), sql.ColumnsEQ(docs.C(d.FieldTenantID), q.C(r.FieldTenantID)), sql.In(docs.C(d.FieldStage), "FILL", "VERIFY", "SUPPLEMENT", "RETURNED", "PENDING", "ARRIVAL", "SUBMIT")))
	q.AppendSelectAs(posts.C(s.FieldOrgID), "candidate_primary").AppendSelectAs(docs.C(d.FieldOrgID), "candidate_store").AppendSelectAs(docs.C(d.FieldOtherOrgID), "candidate_other")
}

// activeCandidateDay 两类表使用相同有效日列。
func activeCandidateDay(t *sql.SelectTable, day time.Time) *sql.Predicate {
	return sql.And(sql.LTE(t.C(e.FieldValidFrom), day), sql.Or(sql.IsNull(t.C(e.FieldValidUntil)), sql.GT(t.C(e.FieldValidUntil), day)))
}

// checkCandidateStores 处置名单和真正执行另按完整同名组重新验权。
func (p *pageTicket) checkCandidateStores(v *ent.HcmPerReview) {
	if p.doc.Kind != "ENTRY" || p.doc.Stage == "ARRIVAL" || p.facts.Transfer {
		return
	}
	owner := p.t.team.Members[uint32(p.doc.OwnerMember)]
	for _, key := range []string{"candidate_primary", "candidate_store", "candidate_other"} {
		value, err := v.Value(key)
		if err != nil {
			continue
		}
		if id, ok := value.(int64); ok && id > 0 && !p.t.coversCandidates(owner, []int64{id}) {
			p.facts.Transfer = true
		}
	}
}
