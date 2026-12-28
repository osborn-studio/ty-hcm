// 预检与签发按组回查直接入职、异动的核准政策和业务原件，切片阶段只查内存。
package perstore

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

// CurrentPayrollSources 只加载当前企业本次预览已经引用的原件。
type CurrentPayrollSources struct {
	tenant   int64                             // 已授权企业
	policies map[int64]*ent.HcmPerPolicy       // 已核准的责任组合
	visits   map[int64]*ent.HcmPerArrival      // 原亲验
	checks   map[int64]*ent.HcmPerArrivalCheck // 对应到岗确认
	posts    map[int64]*ent.HcmPerSegment      // 调动前任职
	jobs     map[int64]*ent.HcmPerEmployment   // 派出工作
}

// LoadCurrentPayroll 只收集新版引用，旧件和启用名单各走自己的读取路径。
func LoadCurrentPayroll(ctx context.Context, db *ent.Client, tenant int64, rows []*ent.HcmPerBasis) (*CurrentPayrollSources, error) {
	x := &CurrentPayrollSources{tenant: tenant, policies: map[int64]*ent.HcmPerPolicy{}, visits: map[int64]*ent.HcmPerArrival{},
		checks: map[int64]*ent.HcmPerArrivalCheck{}, posts: map[int64]*ent.HcmPerSegment{}, jobs: map[int64]*ent.HcmPerEmployment{}}
	for _, r := range rows {
		if r.ProofSchema != "DIRECT" && r.ProofSchema != "MOVE" {
			continue
		}
		v, err := readCurrentProof(r)
		if err == nil && v.origin.Tenant == tenant {
			x.collect(v)
		}
	}
	// 空引用不触库，解析错误由当前片的核验器拒绝。
	if len(x.policies) == 0 {
		return x, nil
	}
	return x, x.load(ctx, db)
}

// load 批量读取核准版本后按引用类型装载原件。
func (x *CurrentPayrollSources) load(ctx context.Context, db *ent.Client) error {
	policies, err := db.HcmPerPolicy.Query().Where(p.TenantID(x.tenant), p.IDIn(openingIDs(x.policies)...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range policies {
		x.policies[row.ID] = row
	}
	if err = x.loadVisits(ctx, db); err != nil {
		return err
	}
	return x.loadPosts(ctx, db)
}

// collect 直接入职以亲验编号定位，异动只能引用原任职。
func (x *CurrentPayrollSources) collect(v payrollProof) {
	x.policies[v.origin.Policy] = nil
	if v.term != nil {
		x.posts[v.origin.Prior] = nil
		return
	}
	if id, ok := payrollID(v.entry.Attendance); ok {
		x.visits[id] = nil
	}
}

// loadVisits 亲验和对应的到岗确认按时间和执行指令复核。
func (x *CurrentPayrollSources) loadVisits(ctx context.Context, db *ent.Client) error {
	if len(x.visits) == 0 {
		return nil
	}
	ids := openingIDs(x.visits)
	visits, err := db.HcmPerArrival.Query().Where(a.TenantID(x.tenant), a.IDIn(ids...), a.Kind("INSPECT")).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range visits {
		x.visits[r.ID] = r
	}
	// 同一亲验不得对应多份采用中的确认。
	checks, err := db.HcmPerArrivalCheck.Query().Where(c.TenantID(x.tenant), c.InspectionIDIn(ids...), c.State("CONFIRMED")).All(ctx)
	if err != nil {
		return err
	}
	x.indexChecks(checks)
	return nil
}

// indexChecks 出现重复采用时保留冲突，禁止任取其一。
func (x *CurrentPayrollSources) indexChecks(checks []*ent.HcmPerArrivalCheck) {
	for _, r := range checks {
		id := *r.InspectionID
		if _, exists := x.checks[id]; exists {
			x.checks[id] = nil
		} else {
			x.checks[id] = r
		}
	}
}

// loadPosts 原工作可以已截止，不能被另一工作或替换后的段冒用。
func (x *CurrentPayrollSources) loadPosts(ctx context.Context, db *ent.Client) error {
	if len(x.posts) == 0 {
		return nil
	}
	posts, err := db.HcmPerSegment.Query().Where(s.TenantID(x.tenant), s.IDIn(openingIDs(x.posts)...), s.ReplacedByIsNil()).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range posts {
		x.posts[r.ID] = r
		x.jobs[r.EmploymentID] = nil
	}
	// 另核派出雇佣编号和雇主。
	jobs, err := db.HcmPerEmployment.Query().Where(j.TenantID(x.tenant), j.IDIn(openingIDs(x.jobs)...)).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range jobs {
		x.jobs[r.ID] = r
	}
	return nil
}

// Matches 新版核算只能采用同一来源的唯一实际生效回执。
func (x *CurrentPayrollSources) Matches(rows []*ent.HcmPerBasis, effects []*ent.HcmPerEffect) bool {
	if len(rows) == 0 {
		return false
	}
	r := rows[0]
	if r.ProofSchema != "DIRECT" && r.ProofSchema != "MOVE" {
		return true
	}
	if x == nil || len(effects) != 1 {
		return false
	}
	// 先对上已采用的原件，再按入职和异动分别核实。
	v, err := readCurrentProof(r)
	if err != nil || !v.origin.received(r, effects[0]) || !v.policy(x.policies[v.origin.Policy]) {
		return false
	}
	if v.term == nil {
		return x.direct(v, effects[0])
	}
	return effects[0].SourceKind == v.term.Axis && x.moved(v)
}

// received 受理原号、版本和规范化摘要都必须与落地凭据相同。
func (o PayrollOrigin) received(r *ent.HcmPerBasis, e *ent.HcmPerEffect) bool {
	return e != nil && e.TenantID == o.Tenant && e.BookID == r.OriginBookID && e.RevisionID == o.Revision &&
		e.SourceSystem == o.System && e.SourceKey == o.Claim && e.SourceVersion == o.ClaimVersion && e.Digest == o.ClaimDigest &&
		e.ExecutionID > 0 && e.ResultRef != ""
}

// policy 原职责政策必须由双人核准且仍覆盖生效当日的公司、门店和账套。
func (v payrollProof) policy(row *ent.HcmPerPolicy) bool {
	o := v.origin
	if row == nil || row.PolicyKey != o.Key || row.RevisionNo != o.Edition || row.ApprovalRef != o.Approval {
		return false
	}
	org, ok := payrollID(v.entry.Store)
	if !ok {
		return false
	}
	// 调动的账套记录在顶层原单。
	book := v.entry.Book
	if v.term != nil {
		book = v.term.Book
	}
	id, ok := payrollID(book)
	f := openingFacts{openingOrigin: openingOrigin{Book: id, From: o.From}, openingDuties: openingDuties{Company: v.entry.Company, Org: org}}
	return ok && f.approved(row)
}

// direct 亲验、到岗确认、实际日和办理回执来自同一修订。
func (x *CurrentPayrollSources) direct(v payrollProof, e *ent.HcmPerEffect) bool {
	id, ok := payrollID(v.entry.Attendance)
	r, k := x.visits[id], x.checks[id]
	if !ok || r == nil || k == nil || e.SourceKind != "ENTRY" || r.BookID != e.BookID || r.RevisionID != e.RevisionID {
		return false
	}
	return k.BookID == r.BookID && k.RevisionID == r.RevisionID && k.CaseID == r.CaseID && k.EntryExecID == e.ExecutionID &&
		r.ActualDay != nil && r.ActualDay.Format(time.DateOnly) == v.entry.Arrival && r.InspectedAt != nil && !r.InspectedAt.After(e.AppliedAt) &&
		r.ProofRef != "" && r.BasisDigest != ""
}

// moved 调动核原段截止，支援核原额，兼岗不借用主职份额。
func (x *CurrentPayrollSources) moved(v payrollProof) bool {
	t, r := v.term, x.posts[v.origin.Prior]
	if r == nil || r.ID == v.origin.Segment || fmt.Sprint(r.OrgID) != t.Store || r.ValidFrom.Format(time.DateOnly) > t.Day {
		return false
	}
	job := x.jobs[r.EmploymentID]
	if job == nil || job.EmploymentNo != t.Job || job.EmployerKey != t.Company {
		return false
	}
	return validPrior(t, r)
}

// validPrior 按异动类型区分截止的主岗、继续在岗的父段和独立兼岗。
func validPrior(t *TermProof, r *ent.HcmPerSegment) bool {
	if t.Axis == "TRANSFER" {
		return r.Kind == "PRIMARY" && r.ValidUntil != nil && r.ValidUntil.Format(time.DateOnly) == t.Day
	}
	if r.ValidUntil != nil && r.ValidUntil.Format(time.DateOnly) <= t.Day {
		return false
	}
	if t.Axis == "PART_TIME" {
		return r.Kind == "PRIMARY" && r.ShareKey != t.Share
	}
	return t.Axis == "SECONDMENT" && t.ParentSegment == r.SegmentNo && t.ParentOccupancy == r.OccupancyKey && t.Share == r.ShareKey && t.Amount == r.Fte
}
