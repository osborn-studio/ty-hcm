// 按获权门店和观察日期取段键，雇佣、人员、工号与生效依据各批量加载一次。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"time"
	// 引用和来源按同一企业加载。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// rosterFacts 本次查询涉及的正式事实。
type rosterFacts struct {
	exits          map[int64]perstore.RosterCut      // 按雇佣隔离的已生效离职安排。
	previous       map[int64]string                  // 历史永久号
	former         map[int64][]*ent.HcmPerIdentifier // 旧工号
	*rosterSession                                   // 当前事务
	segments       []*ent.HcmPerSegment              // 按日命中段
	jobs           map[int64]*ent.HcmPerEmployment   // 雇佣
	people         map[int64]*ent.HcmPerPerson       // 人员
	numbers        map[int64][]*ent.HcmPerIdentifier // 按公司分配
	states         map[int64][]*ent.HcmPerTerm       // 当期状态
	relations      map[int64][]*ent.HcmPerTerm       // 按生效日排序的用工类型
	revisions      map[int64]*ent.HcmRevision        // 批准修订
	effects        map[int64]*ent.HcmPerEffect       // 生效凭据
}

// facts 未生效申请不能预先增加在职计数。
func (x *rosterSession) facts() error {
	if x.query.View == "PENDING" {
		return nil
	}
	f := x.newRosterFacts()
	if err := f.find(); err != nil || len(f.segments) == 0 {
		return err
	}
	// 正式记录都是先取键再取事实。
	for _, step := range []func() error{f.employments, f.exitPeriods, f.identities, f.origins} {
		if err := step(); err != nil {
			return err
		}
	}
	f.visibleLoans = map[string]bool{}
	if err := f.render(); err != nil {
		return err
	}
	return f.verifyLoans()
}

// render 以下不再读取数据库。
func (f *rosterFacts) render() error {
	for _, seg := range f.segments {
		if err := f.emit(seg); err != nil {
			return err
		}
	}
	return nil
}

// find 历史与离职以实际段的终止边界核对。
func (f *rosterFacts) find() error {
	var ids []int64
	for key := range f.stores {
		if id, err := per.RecordID(key); err == nil {
			ids = append(ids, id)
		}
	}
	from, _ := time.Parse(time.DateOnly, f.span.From)
	end, _ := time.Parse(time.DateOnly, f.span.Until)
	q := f.Tx.HcmPerSegment.Query().Where(hcmpersegment.TenantID(f.access.q.Tenant), hcmpersegment.ReplacedByIsNil(), hcmpersegment.OrgIDIn(ids...), hcmpersegment.ValidFromLT(end))
	// 在职和历史均按实际交集，离职另按末个有效日匹配。
	if f.query.View == "EXITED" {
		q.Where(hcmpersegment.ValidUntilNotNil(), hcmpersegment.ValidUntilLTE(end))
	} else {
		q.Where(hcmpersegment.Or(hcmpersegment.ValidUntilIsNil(), hcmpersegment.ValidUntilGT(from)))
	}
	// 详情轮询只核这一人的任职段，不加载同店其他人。
	if f.focus != nil {
		q.Where(hcmpersegment.EmploymentIDIn(f.focus.jobs...))
	}
	rows, err := q.All(f.ctx)
	f.segments = rows
	return err
}

// employments 雇佣与状态均按已筛选的任职键读取。
func (f *rosterFacts) employments() error {
	ids := make([]int64, 0, len(f.segments))
	for _, s := range f.segments {
		ids = append(ids, s.EmploymentID)
	}
	tenant := f.access.q.Tenant
	jobs, err := f.Tx.HcmPerEmployment.Query().Where(hcmperemployment.TenantID(tenant), hcmperemployment.IDIn(ids...)).All(f.ctx)
	if err != nil {
		return err
	}
	// 当前批次按雇佣编号索引。
	for _, j := range jobs {
		f.jobs[j.ID] = j
	}
	return f.terms(tenant, ids)
}

// terms 一次批量读取状态和用工类型，已被替换的期间不参与任何筛选。
func (f *rosterFacts) terms(tenant int64, ids []int64) error {
	rows, err := f.Tx.HcmPerTerm.Query().Where(hcmperterm.TenantID(tenant), hcmperterm.EmploymentIDIn(ids...),
		hcmperterm.ReplacedByIsNil(), hcmperterm.AxisIn("STATUS", "RELATION")).Order(hcmperterm.ByValidFrom()).All(f.ctx)
	if err != nil {
		return err
	}
	// 两种期间可独立变更，按同一工作分别索引。
	f.relations = map[int64][]*ent.HcmPerTerm{}
	for _, r := range rows {
		if r.Axis == "RELATION" {
			f.relations[r.EmploymentID] = append(f.relations[r.EmploymentID], r)
		} else {
			f.states[r.EmploymentID] = append(f.states[r.EmploymentID], r)
		}
	}
	return nil
}

// identities 同一人在不同公司有各自独立的工号。
func (f *rosterFacts) identities() error {
	ids := make([]int64, 0, len(f.jobs))
	for _, j := range f.jobs {
		ids = append(ids, j.PersonID)
	}
	tenant := f.access.q.Tenant
	if err := f.workPeople(tenant, ids); err != nil {
		return err
	}
	return f.staffNumbers(tenant, ids)
}

// staffNumbers 不读取证件及外部身份字段。
func (f *rosterFacts) staffNumbers(tenant int64, ids []int64) error {
	rows, err := f.Tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(tenant), hcmperidentifier.PersonIDIn(ids...),
		hcmperidentifier.Kind("STAFF")).All(f.ctx)
	if err != nil {
		return err
	}
	f.former = map[int64][]*ent.HcmPerIdentifier{}
	for _, r := range rows {
		f.rememberNumber(r)
	}
	return nil
}

// origins 限定已生效段引用的原单修订，正文不随结果加载。
func (f *rosterFacts) origins() error {
	ids := make([]int64, 0, len(f.segments))
	for _, s := range f.segments {
		ids = append(ids, s.RevisionID)
	}
	tenant := f.access.q.Tenant
	rows, err := f.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(tenant), hcmrevision.IDIn(ids...)).
		Select(hcmrevision.FieldID, hcmrevision.FieldBookID, hcmrevision.FieldCaseID, hcmrevision.FieldRevisionNo, hcmrevision.FieldVersion).All(f.ctx)
	if err != nil {
		return err
	}
	// 原单引用只保留实际修订。
	for _, r := range rows {
		f.revisions[r.ID] = r
	}
	return f.receipts(tenant, ids)
}

// receipts 只采用相同来源的真实生效凭据。
func (f *rosterFacts) receipts(tenant int64, ids []int64) error {
	effects, err := f.Tx.HcmPerEffect.Query().Where(hcmpereffect.TenantID(tenant), hcmpereffect.RevisionIDIn(ids...)).All(f.ctx)
	if err != nil {
		return err
	}
	for _, r := range effects {
		f.effects[r.RevisionID] = r
	}
	return nil
}

// emit 只对本行有查阅与查询资格的期间核对生效凭据，避免以错误暴露隐藏段。
func (f *rosterFacts) emit(s *ent.HcmPerSegment) error {
	j := f.jobs[s.EmploymentID]
	if j == nil || f.people[j.PersonID] == nil {
		return roles.ErrConflict
	}
	p := f.people[j.PersonID]
	s, j = f.rosterWork(s, j)
	span, ok := f.observation(s, j)
	if !ok || !f.queryable(s, p, span) {
		return nil
	}
	// 获准查阅的记录仍须有同账套完整来源，不能用历史值补齐。
	r, e := f.revisions[s.RevisionID], f.effects[s.RevisionID]
	if p.State != "ACTIVE" || r == nil || e == nil || r.BookID != s.OriginBookID || e.BookID != r.BookID {
		return roles.ErrConflict
	}
	return f.emitPeriod(s, j, p, span)
}

// queryable 先核验本段真实归属，不读待筛选的原文，工号、状态切片后再次按交集判定。
func (f *rosterFacts) queryable(s *ent.HcmPerSegment, p *ent.HcmPerPerson, span orgfacts.Period) bool {
	raw := &api.PersonnelRosterItem{Company: f.jobs[s.EmploymentID].EmployerKey, Store: fmt.Sprint(s.OrgID), PayGroup: s.PayGroup}
	fact := rosterFact{raw: raw, person: p, span: span, assignment: orgfacts.Assignment{Kind: s.Kind}}
	readers, bounds := f.observationReaders(fact)
	for i := 1; i < len(bounds); i++ {
		view := readers.covering(orgfacts.Period{From: bounds[i-1], Until: bounds[i]})
		if len(view) > 0 && view.canQuery(f.query) {
			return true
		}
	}
	return false
}

// emitPeriod 不在其他账套投影原单引用。
func (f *rosterFacts) emitPeriod(s *ent.HcmPerSegment, j *ent.HcmPerEmployment, p *ent.HcmPerPerson, span orgfacts.Period) error {
	r, e := f.revisions[s.RevisionID], f.effects[s.RevisionID]
	raw := &api.PersonnelRosterItem{Name: &p.DisplayName, PersonNo: p.PersonNo, Company: j.EmployerKey, EmploymentNo: j.EmploymentNo, SegmentNo: s.SegmentNo,
		Store: fmt.Sprint(s.OrgID), Position: s.PositionKey, PayGroup: s.PayGroup, Department: segmentDepartmentID(s), Kind: s.Kind}
	// 旧人员备注没有逐工作归属与生效日，获权页另按工作查当日版。
	// 只有原账套可以关联自己的受理依据。
	if r.BookID == f.Actor.BookID {
		raw.CaseId, raw.RevisionNo, raw.AppliedAt = fmt.Sprint(r.CaseID), fmt.Sprint(r.RevisionNo), e.AppliedAt.UTC().Format(time.RFC3339Nano)
	}
	f.sources = append(f.sources, orgDigest(r, e.ID, f.exits[j.ID]))
	// 分别保留观察期间与当前主职，用于查看和写入复核。
	fact := rosterFact{raw: raw, person: p, span: span, org: uint32(s.OrgID), assignment: formalAssignment(s, j, p.PersonNo)}
	fact.employment = j.ID
	fact.currentOrg = fact.activeStore(f.access.q.Date, rosterSpan(j.ValidFrom, j.ValidUntil))
	return f.status(fact, j)
}

// observation 已结束的原段和已离职雇佣不能在后一天计入在职。
func (f *rosterFacts) observation(s *ent.HcmPerSegment, j *ent.HcmPerEmployment) (orgfacts.Period, bool) {
	span := rosterSpan(s.ValidFrom, s.ValidUntil)
	switch f.query.View {
	case "HISTORY":
		if span.Until == "" || span.Until > f.access.q.Date {
			return orgfacts.Period{}, false
		}
	// 离职仅在真实结束后显示。
	case "EXITED":
		if j.ValidUntil == nil || j.ExitRef == nil || s.ValidUntil == nil || !j.ValidUntil.Equal(*s.ValidUntil) || span.Until > f.access.q.Date {
			return orgfacts.Period{}, false
		}
		span.From = s.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	return rosterClip(f.span, span, rosterSpan(j.ValidFrom, j.ValidUntil))
}

// status 每一状态和工号按业务日期求交，月内变化不重复计算段数。
func (f *rosterFacts) status(fact rosterFact, j *ent.HcmPerEmployment) error {
	matched := false
	for _, state := range f.states[j.ID] {
		span, ok := rosterClip(fact.span, rosterSpan(state.ValidFrom, state.ValidUntil))
		if !ok {
			continue
		}
		// 使用切片期间内真实状态。
		matched = true
		fact.raw.Status = state.ValueKey
		if f.query.View == "EXITED" {
			fact.raw.Status = "EXITED"
		}
		if err := f.relation(fact, span, j); err != nil {
			return err
		}
	}
	return rosterDependency(matched)
}

// staff 工号必须来自同一永久人员的同一雇主。
func (f *rosterFacts) staff(fact rosterFact, span orgfacts.Period, j *ent.HcmPerEmployment) error {
	matched := false
	for _, number := range f.numbers[j.PersonID] {
		if number.Namespace != j.EmployerKey {
			continue
		}
		part, ok := rosterClip(span, rosterSpan(number.ValidFrom, number.ValidUntil))
		if !ok {
			continue
		}
		// 只投影工号有效期间。
		matched = true
		fact.oldPerson, fact.oldStaff = f.previous[j.PersonID], f.oldNumber(number)
		fact.span, fact.raw.StaffNo = part, number.ValueKey
		if err := f.include(fact); err != nil {
			return err
		}
	}
	return rosterDependency(matched)
}

// rosterDependency 缺必要引用不可当作无匹配。
func rosterDependency(matched bool) error {
	if !matched {
		return roles.ErrConflict
	}
	return nil
}

// newRosterFacts 历史和正式日名册共享同一批量读取器。
func (x *rosterSession) newRosterFacts() *rosterFacts {
	return &rosterFacts{rosterSession: x, jobs: map[int64]*ent.HcmPerEmployment{}, people: map[int64]*ent.HcmPerPerson{},
		numbers: map[int64][]*ent.HcmPerIdentifier{}, states: map[int64][]*ent.HcmPerTerm{}, revisions: map[int64]*ent.HcmRevision{}, effects: map[int64]*ent.HcmPerEffect{}}
}

// workPeople 先批量定位真实人员及本人回避所需的现行根。
func (f *rosterFacts) workPeople(tenant int64, ids []int64) error {
	subjects := hcmperperson.Or(hcmperperson.IDIn(ids...), hcmperperson.PersonKey(f.access.q.Actor))
	people, err := f.Tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(tenant), subjects).All(f.ctx)
	if err != nil {
		return err
	}
	// 复用同一人员记录。
	if err := f.resolvePeople(people); err != nil {
		return err
	}
	f.resolveActor(people)
	return nil
}
