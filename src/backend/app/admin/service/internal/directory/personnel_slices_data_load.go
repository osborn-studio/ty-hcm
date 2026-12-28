// 工资预览按整组批量装配事实，查询次数不随人员或切片数增长。
package directory

import (
	"encoding/json"
	"slices"
	"time"
	// 批量取数只读取正式记录，正文仅在待核原单排查时解析。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// payrollForms 尚未办结的人员原单所用的固定表单，其他业务的修订不参与待核排查。
var payrollForms = []string{"entry", "history", "resolution", "exit", "secondment", "transfer", "term"}

// payrollShare 是重叠核对索引的键：同一雇佣的同一计薪份额。
type payrollShare struct {
	employment int64  // 雇佣标识
	share      string // 份额标识
}

// payrollData 保存一次预览所需的批量事实和受控来源。
type payrollData struct {
	returns   map[int64]int64                 // 已核准整段退占的任职及其修订
	batch     *payrollBatch                   // 冻结契约的当前请求
	facts     *rosterFacts                    // 复用名册批量加载结果
	segments  []*ent.HcmPerSegment            // 本月同雇主同工资组的全部正式段
	parents   map[int64]*ent.HcmPerSegment    // 借调实际父段
	basis     map[int64][]*ent.HcmPerBasis    // 按段归档的批准依据
	revisions map[int64]*ent.HcmRevision      // 来源原单修订
	effects   map[int64][]*ent.HcmPerEffect   // 来源实际生效凭证
	current   *perstore.CurrentPayrollSources // 直接入职亲验、调动原段和核准政策
	opening   *perstore.OpeningPayrollSources // 启用单的独立核准、来源及政策
	// 以下为内存索引，渲染阶段不再访问数据库。
	shares        map[payrollShare][]*ent.HcmPerSegment // 同雇佣同份额的非借调段索引
	accounts      map[uint32]payrollAccount             // 按门店缓存的核算范围
	awaitSegments map[string][]string                   // 待核原单按任职段号索引的生效首日
	awaitJobs     map[string][]string                   // 待核原单按雇佣号索引的生效首日
}

// newPayrollData 初始化批量索引，渲染阶段不再访问数据库。
func newPayrollData(b *payrollBatch) *payrollData {
	// 复制会话并清空名册条件，复用取数时不按原查询的工号筛选历史号。
	session := *b.rosterSession
	session.query = &api.PersonnelRosterQuery{}
	f := &rosterFacts{rosterSession: &session, jobs: map[int64]*ent.HcmPerEmployment{}, people: map[int64]*ent.HcmPerPerson{},
		numbers: map[int64][]*ent.HcmPerIdentifier{}, states: map[int64][]*ent.HcmPerTerm{}}
	return &payrollData{batch: b, facts: f, parents: map[int64]*ent.HcmPerSegment{}, basis: map[int64][]*ent.HcmPerBasis{},
		revisions: map[int64]*ent.HcmRevision{}, effects: map[int64][]*ent.HcmPerEffect{}, shares: map[payrollShare][]*ent.HcmPerSegment{},
		accounts: map[uint32]payrollAccount{}, awaitSegments: map[string][]string{}, awaitJobs: map[string][]string{}}
}

// load 每个加载步骤至多执行一次批量查询，任何存储故障都终止预览。
func (d *payrollData) load() error {
	steps := []func() error{d.loadSegments, d.loadFacts, d.loadBasis, d.loadReturns, d.loadParents, d.loadSources, d.loadAwaits}
	for _, step := range steps {
		// 循环只依次执行固定的批量步骤，不含逐条查询。
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// loadSegments 读取本月同工资组的全部正式段，不用可见门店过滤整组。
func (d *payrollData) loadSegments() error {
	b := d.batch
	q := b.Tx.HcmPerSegment.Query().Where(hcmpersegment.TenantID(b.access.q.Tenant), hcmpersegment.ReplacedByIsNil(),
		hcmpersegment.PayGroup(b.request.PayGroup), hcmpersegment.ValidFromLT(payrollTime(b.span.Until)))
	rows, err := q.Where(hcmpersegment.Or(hcmpersegment.ValidUntilIsNil(), hcmpersegment.ValidUntilGT(payrollTime(b.span.From)))).All(b.ctx)
	d.segments, d.facts.segments = rows, rows
	return err
}

// loadFacts 复用名册现有雇佣、状态、人员和工号批量查询，再按真实雇主划定本组。
func (d *payrollData) loadFacts() error {
	if err := d.facts.employments(); err != nil {
		return err
	}
	if err := d.facts.identities(); err != nil {
		return err
	}
	// 其他雇主的段不进入本组，也不参与重叠核对。
	d.segments = d.employerSegments()
	d.shares = payrollShares(d.segments)
	return nil
}

// employerSegments 只保留请求真实雇主的正式段。
func (d *payrollData) employerSegments() []*ent.HcmPerSegment {
	out := make([]*ent.HcmPerSegment, 0, len(d.facts.segments))
	for _, segment := range d.facts.segments {
		// 缺少雇佣的段没有真实雇主，无法归入任何组。
		if job := d.facts.jobs[segment.EmploymentID]; job != nil && job.EmployerKey == d.batch.request.Company {
			out = append(out, segment)
		}
	}
	return out
}

// payrollShares 按雇佣和份额建立非借调段索引，重叠核对不做全段两两扫描。
func payrollShares(segments []*ent.HcmPerSegment) map[payrollShare][]*ent.HcmPerSegment {
	index := map[payrollShare][]*ent.HcmPerSegment{}
	for _, segment := range segments {
		// 借调沿用原雇佣与份额，不参与同份额重叠核对。
		if segment.Kind != "SECONDMENT" {
			key := payrollShare{segment.EmploymentID, segment.ShareKey}
			index[key] = append(index[key], segment)
		}
	}
	return index
}

// loadBasis 一次加载本组全部正式段的未替换批准依据。
func (d *payrollData) loadBasis() error {
	b := d.batch
	ids := payrollSegmentIDs(d.segments)
	// 空组不发起查询。
	if len(ids) == 0 {
		return nil
	}
	rows, err := b.Tx.HcmPerBasis.Query().Where(hcmperbasis.TenantID(b.access.q.Tenant), hcmperbasis.SegmentIDIn(ids...),
		hcmperbasis.ReplacedByIsNil()).All(b.ctx)
	if err != nil {
		return err
	}
	// 按段归档，渲染阶段直接按片取用。
	for _, row := range rows {
		d.basis[row.SegmentID] = append(d.basis[row.SegmentID], row)
	}
	d.current, err = perstore.LoadCurrentPayroll(b.ctx, b.Tx.Client(), b.access.q.Tenant, rows)
	if err != nil {
		return err
	}
	d.opening, err = perstore.LoadOpeningPayroll(b.ctx, b.Tx.Client(), b.access.q.Tenant, rows)
	return err
}

// payrollSegmentIDs 提取正式段主键，主键天然不重复。
func payrollSegmentIDs(segments []*ent.HcmPerSegment) []int64 {
	ids := make([]int64, 0, len(segments))
	for _, segment := range segments {
		ids = append(ids, segment.ID)
	}
	return ids
}

// loadParents 一次读取借调父段，父段本身仍须单独核对可见性和账套范围。
func (d *payrollData) loadParents() error {
	b := d.batch
	ids := payrollParentIDs(d.segments)
	// 没有带父段的支援行时不发起查询。
	if len(ids) == 0 {
		return nil
	}
	rows, err := b.Tx.HcmPerSegment.Query().Where(hcmpersegment.TenantID(b.access.q.Tenant),
		hcmpersegment.IDIn(ids...), hcmpersegment.ReplacedByIsNil()).All(b.ctx)
	if err != nil {
		return err
	}
	// 父段记录按主键索引，可见性留到逐片核对。
	for _, row := range rows {
		d.parents[row.ID] = row
	}
	return nil
}

// payrollParentIDs 汇总借调段引用的父段标识并去重。
func payrollParentIDs(segments []*ent.HcmPerSegment) []int64 {
	seen := map[int64]bool{}
	var ids []int64
	for _, segment := range segments {
		// 只处理带实际父段的支援行。
		if segment.Kind == "SECONDMENT" && segment.ParentID != nil && !seen[*segment.ParentID] {
			seen[*segment.ParentID] = true
			ids = append(ids, *segment.ParentID)
		}
	}
	return ids
}

// loadSources 修订号先排序去重再批量读取来源原单，压力样本下不超过参数上限。
func (d *payrollData) loadSources() error {
	b := d.batch
	ids := payrollUnique(d.sourceIDs())
	// 空组不发起查询。
	if len(ids) == 0 {
		return nil
	}
	rows, err := b.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(b.access.q.Tenant), hcmrevision.IDIn(ids...)).
		Select(hcmrevision.FieldID, hcmrevision.FieldTenantID, hcmrevision.FieldBookID, hcmrevision.FieldCaseID, hcmrevision.FieldRevisionNo,
			hcmrevision.FieldVersion, hcmrevision.FieldApprovalState).All(b.ctx)
	if err != nil {
		return err
	}
	// 原单正文不随结果加载，只保留账套、原单和批准状态。
	for _, row := range rows {
		d.revisions[row.ID] = row
	}
	return d.loadEffects(ids)
}

// sourceIDs 汇总本组全部可能采用的来源修订，重复引用交由排序去重合并。
func (d *payrollData) sourceIDs() []int64 {
	var ids []int64
	for _, segment := range d.segments {
		ids = append(ids, segment.RevisionID)
		if rev := d.returns[segment.ID]; rev > 0 {
			ids = append(ids, rev)
		}
		ids = d.employmentSources(ids, segment.EmploymentID)
		for _, row := range d.basis[segment.ID] {
			ids = append(ids, row.RevisionID)
		}
	}
	// 父段的原单只在获权时采用，仍需一并加载。
	for _, parent := range d.parents {
		ids = append(ids, parent.RevisionID)
	}
	return ids
}

// employmentSources 加入雇佣、人员、工号和在职状态的批准修订。
func (d *payrollData) employmentSources(ids []int64, employment int64) []int64 {
	job := d.facts.jobs[employment]
	if job == nil {
		return ids
	}
	ids = append(ids, job.RevisionID)
	if person := d.facts.people[job.PersonID]; person != nil {
		ids = append(ids, person.RevisionID)
	}
	// 同一人员的工号和该雇佣的状态轴都来自已批量加载的未替换记录。
	for _, row := range d.facts.numbers[job.PersonID] {
		ids = append(ids, row.RevisionID)
	}
	for _, row := range d.facts.states[job.ID] {
		ids = append(ids, row.RevisionID)
	}
	return ids
}

// payrollUnique 排序并去重修订号，批量查询的参数数量不随引用次数增长。
func payrollUnique(ids []int64) []int64 {
	slices.Sort(ids)
	return slices.Compact(ids)
}

// loadEffects 批量读取这批原单的全部生效凭据，重复或错配的凭据不会被覆盖。
func (d *payrollData) loadEffects(ids []int64) error {
	b := d.batch
	rows, err := b.Tx.HcmPerEffect.Query().Where(hcmpereffect.TenantID(b.access.q.Tenant), hcmpereffect.RevisionIDIn(ids...)).All(b.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		d.effects[row.RevisionID] = append(d.effects[row.RevisionID], row)
	}
	return nil
}

// loadAwaits 独立批量读取已送审且未办结的人员原单，不依赖已生效段引用的修订。
func (d *payrollData) loadAwaits() error {
	b := d.batch
	rows, err := b.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(b.access.q.Tenant), hcmrevision.FormKeyIn(payrollForms...),
		hcmrevision.SubmittedAtNotNil(), hcmrevision.ApprovalStateNotIn("DRAFT", "VOID", "RETURNED", "WITHDRAWN")).All(b.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	return d.indexAwaits(rows)
}

// indexAwaits 尚无实际生效凭证的原单按任职段号和雇佣号登记生效首日。
func (d *payrollData) indexAwaits(rows []*ent.HcmRevision) error {
	applied, err := d.applied(rows)
	if err != nil {
		return err
	}
	for _, row := range rows {
		// 已实际生效的原单不属于待核行。
		if !slices.Contains(applied, row.ID) {
			d.rememberAwait(row)
		}
	}
	return nil
}

// applied 批量读取这批原单中已有实际生效凭证的修订号。
func (d *payrollData) applied(rows []*ent.HcmRevision) ([]int64, error) {
	b := d.batch
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	// 一次读取这批原单的全部生效凭证。
	effects, err := b.Tx.HcmPerEffect.Query().Where(hcmpereffect.TenantID(b.access.q.Tenant),
		hcmpereffect.RevisionIDIn(payrollUnique(ids)...)).All(b.ctx)
	if err != nil {
		return nil, err
	}
	// 只保留已有凭据的修订号。
	applied := make([]int64, 0, len(effects))
	for _, effect := range effects {
		applied = append(applied, effect.RevisionID)
	}
	return payrollUnique(applied), nil
}

// rememberAwait 解析原单固定载荷，按任职段号和雇佣号登记其生效首日。
func (d *payrollData) rememberAwait(row *ent.HcmRevision) {
	var p entryPayload
	// 载荷无法解析的原单无法定位对象，不参与命中。
	if json.Unmarshal(row.Payload, &p) != nil {
		return
	}
	day := payrollBusinessDay(row)
	// 异动原单以批准的生效首日为准，并同时指向原雇佣。
	if p.Term != nil {
		day = p.Term.Day
		d.awaitJobs[p.Term.Job] = append(d.awaitJobs[p.Term.Job], day)
	}
	if p.Segment != "" {
		d.awaitSegments[p.Segment] = append(d.awaitSegments[p.Segment], day)
	}
}

// payrollBusinessDay 入职和历史采用以原单业务日为生效首日。
func payrollBusinessDay(row *ent.HcmRevision) string {
	if row.BusinessDate == nil {
		return ""
	}
	return row.BusinessDate.Format(time.DateOnly)
}
