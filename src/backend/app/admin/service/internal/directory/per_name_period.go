// 同名详情对当前候选逐段重核范围，历史主职单独核名册职责，不借现店读取旧店。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"maps"
	"slices"
	"time"
)

// namePeriodScope 只对当前一对资料取主职段，已失效的旧段不能补权。
type namePeriodScope struct {
	*workSession
	reviewers map[int64]uint32                // 仅名单采用按各候选的签署成员核查过去期间
	day       string                          // 当前账套日
	jobs      map[int64]*ent.HcmPerEmployment // 候选的实际雇佣
	fields    perstore.FieldVersions          // 工作所属公司字段矩阵
}

// namePeriods 详情与落意见共用，冻结组保留原样，另附本次授权结果。
func (x *workSession) namePeriods(c *perstore.Candidate, set perstore.CandidateSet) error {
	if c.Photo != "NEVER" && c.Photo != "PURGED" {
		return nil
	}
	day, err := orgclock.Day(x.Now, x.team.Book.TimeZone)
	if err != nil {
		return err
	}
	scope := namePeriodScope{workSession: x, day: day, jobs: map[int64]*ent.HcmPerEmployment{}}
	if err = scope.periods([]*perstore.Candidate{c}, set.Tenant); err != nil {
		return err
	}
	// 后续每一步取同一候选的授权期间，空结果也不能回退到所有工作。
	for i := range set.Rows {
		if set.Rows[i].ID == c.ID {
			set.Rows[i].History = c.History
		}
	}
	return nil
}

// periods 历史主岗只认本账套真实工作，跨账须另有权限。
func (n *namePeriodScope) periods(candidates []*perstore.Candidate, tenant int64) error {
	byPerson := periodCandidates(candidates)
	rows, err := n.Tx.HcmPerEmployment.Query().Where(e.TenantID(tenant), e.PersonIDIn(slices.Sorted(maps.Keys(byPerson))...), e.OriginBookID(int64(n.Actor.BookID))).ForShare().All(n.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	ids, companies := n.index(rows)
	// 字段版本与未被替代的主职段均整批核实。
	n.fields, err = perstore.LoadFieldVersions(n.ctx, n.Tx.Client(), tenant, companies)
	if err != nil {
		return err
	}
	parts, err := n.Tx.HcmPerSegment.Query().Where(s.TenantID(tenant), s.EmploymentIDIn(ids...), s.Kind("PRIMARY"), s.ReplacedByIsNil()).Order(s.ByValidFrom(), s.ByID()).ForShare().All(n.ctx)
	if err != nil {
		return err
	}
	for _, part := range parts {
		for _, c := range byPerson[n.jobs[part.EmploymentID].PersonID] {
			n.include(c, part)
		}
	}
	return nil
}

// periodCandidates 多份申请可命中同一原档，沿每份在办组的实际工作分别核权。
func periodCandidates(rows []*perstore.Candidate) map[int64][]*perstore.Candidate {
	out := map[int64][]*perstore.Candidate{}
	for _, c := range rows {
		c.History = []perstore.NamePeriod{}
		out[c.ID] = append(out[c.ID], c)
		if c.Root != c.ID {
			out[c.Root] = append(out[c.Root], c)
		}
	}
	return out
}

// queuePeriods 批量为无现职的缺图候选补上本次可见的历史期间，现职仍用原核验范围。
func (b *nameQueue) queuePeriods() error {
	var rows []*perstore.Candidate
	for _, g := range b.groups {
		for i := range g.set.Rows {
			c := &g.set.Rows[i]
			if len(c.Works) == 0 && (c.Photo == "NEVER" || c.Photo == "PURGED") {
				rows = append(rows, c)
			}
		}
	}
	if len(rows) == 0 {
		return nil
	}
	// 列表和详情都按当前账套的业务日核准历史主岗。
	day, err := orgclock.Day(b.Now, b.team.Book.TimeZone)
	if err != nil {
		return err
	}
	n := namePeriodScope{workSession: b.workSession, day: day, jobs: map[int64]*ent.HcmPerEmployment{}}
	return n.periods(rows, int64(b.Actor.TenantID))
}

// index 工作和公司仅取候选原档或其当前根。
func (n namePeriodScope) index(rows []*ent.HcmPerEmployment) ([]int64, []string) {
	var ids []int64
	var companies []string
	for _, j := range rows {
		n.jobs[j.ID] = j
		ids = append(ids, j.ID)
		companies = append(companies, j.EmployerKey)
	}
	return ids, companies
}

// include 只保留工作与主职重叠部分。现职按同名组核权，过去期间另核名册。
func (n namePeriodScope) include(c *perstore.Candidate, row *ent.HcmPerSegment) {
	job := n.jobs[row.EmploymentID]
	if job == nil || job.OriginBookID != row.OriginBookID {
		return
	}
	v := perstore.NamePeriod{Work: job.ID, Segment: row.ID, Version: row.Version, From: max(row.ValidFrom.Format(time.DateOnly), job.ValidFrom.Format(time.DateOnly))}
	for _, end := range []*time.Time{job.ValidUntil, row.ValidUntil} {
		if end != nil {
			v.Until = nameEnd(v.Until, end.Format(time.DateOnly))
		}
	}
	if v.From > n.day || v.Until != "" && v.Until <= v.From {
		return
	}
	// 已截止的主职段不继承当前主店核对范围。
	if slices.Contains(c.Works, job.ID) && (v.Until == "" || v.Until > n.day) {
		c.History = append(c.History, v)
		return
	}
	if v.Until != "" && v.Until <= n.day {
		n.past(c, row, v)
	}
}

// nameEnd 取两个左闭右开期间的共同截止。
func nameEnd(a, b string) string {
	if a == "" || b != "" && b < a {
		return b
	}
	return a
}

// past 用当前核对人本人名册权，逐段按其门店、工资组、业务日及字段矩阵裁剪。
func (n namePeriodScope) past(c *perstore.Candidate, row *ent.HcmPerSegment, v perstore.NamePeriod) {
	company := n.jobs[v.Work].EmployerKey
	fields, ok := n.fields.Resolve(company, row.OrgID)
	me := n.periodReviewer(c.ID)
	if !ok || me == nil {
		return
	}
	items := personnelItems(n.team.Catalog)
	for _, r := range me.Rows {
		if r.Kind != "STORE" || r.Key != fmt.Sprint(row.OrgID) || r.Group != "" && r.Group != row.PayGroup {
			continue
		}
		p := pastNamePeriod(v, r.First, r.Last)

		// 按交集首日复用名册原有许可，禁止跨条拼出字段授权。
		q := policy.Request{Tenant: row.TenantID, Book: row.OriginBookID, Member: int64(me.MembershipID), At: n.Now, Date: p.From, Actor: me.Person}
		read := personnelRead{q: q, cat: n.team.Catalog}
		a, ok := read.rosterPermit(r, items[r.ItemID], "EXITED")
		if p.From < p.Until && ok && rosterReader(a.Action) && a.limitFields(company, fields).allowed(q) && !slices.Contains(c.History, p) {
			c.History = append(c.History, p)
		}
	}
}

// pastNamePeriod 仅取历史有效授权与真实主职的交集。
func pastNamePeriod(v perstore.NamePeriod, first, last string) perstore.NamePeriod {
	span, err := per.BusinessPeriod(first, last)
	if err != nil {
		return perstore.NamePeriod{}
	}
	v.From, v.Until = max(v.From, span.From), nameEnd(v.Until, span.Until)
	return v
}

// periodReviewer 仅名单按候选取冻结签署人，其他来源使用本次核对人。
func (n namePeriodScope) periodReviewer(id int64) *scopeproof.Colleague {
	if n.reviewers != nil {
		return n.team.Members[n.reviewers[id]]
	}
	return n.me
}
