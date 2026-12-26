// 经批准的字段才能排序和筛选，行键、摘要与内部标识不直接复用。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
)

// project 先核对授权和期间，再做筛选、投影与计数。
func (x *rosterSession) project(f rosterFact, p rosterProjection, span orgfacts.Period) error {
	r := proto.Clone(f.raw).(*api.PersonnelRosterItem)
	var err error
	if r.Department, err = x.department(f.org, span.From); err != nil {
		return err
	}
	r.First = span.From
	if r.Last, err = per.InclusiveLast(span); err != nil {
		return err
	}
	// 先验证期间，再核对已批准的原文条件。
	values := rosterValues(r)
	for k, v := range rosterFilters(x.query) {
		if !f.matchesFilter(k, v, values[k]) {
			return nil
		}
	}
	x.addVisibleShare(f, p.single(x.query), span)
	x.line(r, f, p, values[x.query.OrderBy])
	return nil
}

// line 同一段的多个授权不可重复计数。
func (x *rosterSession) line(r *api.PersonnelRosterItem, f rosterFact, p rosterProjection, order string) {
	r.Key = rosterSeal("line", x.identity, r.SegmentNo, r.CaseId, r.RevisionNo)
	line := &rosterLine{output: r, person: f.person, view: p, permit: p.single(x.query), primary: f.primary, currentOrg: f.currentOrg, group: r.PayGroup, company: r.Company, day: r.First}
	line.item = per.RosterItem{Key: r.Key, Store: r.Store, Sort: order}
	if f.person != nil {
		line.item.Person, line.item.Employment, line.item.Segment = r.PersonNo, r.EmploymentNo, r.SegmentNo
	}
	x.collect(line)
}

// collect 同一段只计一次，按最早可见期间展示，同日优先采用本账主核算。
func (x *rosterSession) collect(line *rosterLine) {
	r := line.output
	x.sources = append(x.sources, orgDigest(r))
	old := x.rows[r.Key]
	if old != nil && (old.day < line.day || old.day == line.day && (old.primary || !line.primary)) {
		return
	}
	line.view.mask(r)
	x.rows[r.Key] = line
}

// rosterValues 与授权白名单使用同一列名。
func rosterValues(r *api.PersonnelRosterItem) map[string]string {
	return map[string]string{"name": r.Name, "personNo": r.PersonNo, "staffNo": r.StaffNo, "company": r.Company, "store": r.Store,
		"department": r.Department, "payGroup": r.PayGroup, "relation": r.Relation, "status": r.Status, "employmentNo": r.EmploymentNo, "segmentNo": r.SegmentNo}
}

// mask 每个字段均独立按获准的用途投影，禁止直出内部摘要。
func (p rosterProjection) mask(r *api.PersonnelRosterItem) {
	fields := map[string]*string{"name": &r.Name, "personNo": &r.PersonNo, "staffNo": &r.StaffNo, "company": &r.Company,
		"store": &r.Store, "department": &r.Department, "payGroup": &r.PayGroup, "relation": &r.Relation, "status": &r.Status,
		"employmentNo": &r.EmploymentNo, "segmentNo": &r.SegmentNo, "position": &r.Position, "note": &r.Note}
	for k, v := range fields {
		*v = perstore.RosterField(*v, p.mode(k))
	}
	// 关联键和日期不允许用掩码值冒充有效引用。
	if p.mode("origin") != "read" {
		r.CaseId, r.RevisionNo, r.AppliedAt = "", "", ""
	}
	if p.mode("period") != "read" {
		r.First, r.Last = "", ""
	}
	if p.mode("status") != "read" {
		r.Kind = ""
	}
}
