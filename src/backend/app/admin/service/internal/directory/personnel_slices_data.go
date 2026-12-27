// 工资预览先按历史主核算和拟核账套划定本组，再按门店授权、当前账套和各期间逐片决定可见性。
package directory

import (
	"errors"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perroll"
)

// payrollSubject 表示同一真实雇佣下一个月内存职段。
type payrollSubject struct {
	segment *ent.HcmPerSegment    // 实际任职段
	job     *ent.HcmPerEmployment // 实际雇主及雇佣
	person  *ent.HcmPerPerson     // 永久人员档案
	span    orgfacts.Period       // 任职、雇佣和工资月的交集
}

// payrollAccount 保存一个门店自指定首日起的核算范围，按门店缓存。
type payrollAccount struct {
	from    string            // 展开起点，早于该日的期间须重新展开
	primary []per.PrimaryBook // 全部账套的历史主核算责任
	mainErr error             // 历史主核算展开异常
	target  []per.PrimaryBook // 拟核账套自身的主核算责任
	current []per.PrimaryBook // 当前登录账套的汇总责任，仅供只读
}

// calculate 是冻结契约的整组入口：先批量取数，再在内存中切片、逐片核对并投影。
func (b *payrollBatch) calculate() error {
	d := newPayrollData(b)
	if err := d.load(); err != nil {
		return err
	}
	return d.render()
}

// render 逐段求片，隐藏片不进入结果，任何片不可见只标记整组不完整。
func (d *payrollData) render() error {
	for _, subject := range d.subjects() {
		// 循环只在内存中处理已批量加载的正式段。
		d.renderSubject(subject)
	}
	return nil
}

// subjects 只保留请求真实雇主在本月有实际交集的任职。
func (d *payrollData) subjects() []*payrollSubject {
	out := make([]*payrollSubject, 0, len(d.segments))
	for _, segment := range d.segments {
		// 循环只在内存中求交集，不含查询。
		if subject, ok := d.subject(segment); ok {
			out = append(out, subject)
		}
	}
	return out
}

// subject 求任职、雇佣和工资月的半开交集，雇佣已按真实雇主划定。
func (d *payrollData) subject(segment *ent.HcmPerSegment) (*payrollSubject, bool) {
	job := d.facts.jobs[segment.EmploymentID]
	if job == nil {
		return nil, false
	}
	span, ok := rosterClip(d.batch.span, payrollLife(segment), payrollLife(job))
	return &payrollSubject{segment: segment, job: job, person: d.facts.people[job.PersonID], span: span}, ok
}

// renderSubject 先划定本组核算范围，再按全部实际来源边界切片后逐片处理。
func (d *payrollData) renderSubject(s *payrollSubject) {
	account := d.account(uint32(s.segment.OrgID), s.span.From)
	parts, err := perroll.Parts(d.batch.request.Month, payrollPartWindow(s.span), d.sourceBounds(s, account))
	// 任职片无法切开说明来源期间非法，只能标记整组不完整。
	if err != nil {
		d.batch.incomplete = true
		return
	}
	for _, part := range parts {
		// 逐片计算只在内存中进行。
		d.renderPart(s, payrollPeriod(part), account)
	}
}

// renderPart 创建一个片上下文并独立执行分组、可见性核对和投影。
func (d *payrollData) renderPart(s *payrollSubject, part orgfacts.Period, a payrollAccount) {
	c := &payrollSlice{data: d, subject: s, part: part, account: a}
	c.run()
}

// account 取门店的核算范围；请求起点早于已缓存起点时重新展开，展开次数不随切片数增长。
func (d *payrollData) account(org uint32, from string) payrollAccount {
	if cached, ok := d.accounts[org]; ok && cached.from <= from {
		return cached
	}
	cached := d.expandAccount(org, from)
	d.accounts[org] = cached
	return cached
}

// expandAccount 自指定首日展开到月末：历史主核算跨全部账套，当前账套非拟核账套时再取其汇总范围。
func (d *payrollData) expandAccount(org uint32, from string) payrollAccount {
	b := d.batch
	// 任职组织须在整个展开期间存在，门店版本月中生效时不能从月初展开。
	a := orgfacts.Assignment{TenantID: b.Actor.TenantID, OrgID: org, Period: orgfacts.Period{From: from, Until: b.span.Until}}
	cached := payrollAccount{from: from}
	cached.primary, cached.mainErr = per.ExpandBooks(a, b.org, "HR", payrollLinks(b.links, 0, "PRIMARY"))
	cached.target = d.targetBooks(a, cached)
	// 缺映射不得越过账套：只有当前账套的汇总映射能提供只读范围，展开失败时不提供任何只读范围。
	if b.Actor.BookID != b.target {
		cached.current, _ = per.ExpandBooks(a, b.org, "HR", payrollLinks(b.links, b.Actor.BookID, "SUMMARY"))
	}
	return cached
}

// targetBooks 历史主核算正常时直接取拟核账套的责任行，异常时单独展开以判断异常片是否涉及拟核账套。
func (d *payrollData) targetBooks(a orgfacts.Assignment, cached payrollAccount) []per.PrimaryBook {
	if cached.mainErr == nil {
		return payrollBooksOf(cached.primary, d.batch.target)
	}
	rows, _ := per.ExpandBooks(a, d.batch.org, "HR", payrollLinks(d.batch.links, d.batch.target, "PRIMARY"))
	return rows
}

// payrollLinks 按账套和用途筛选核算映射，账套为零表示不限账套。
func payrollLinks(links []per.BookLink, book int64, purpose string) []per.BookLink {
	var out []per.BookLink
	for _, link := range links {
		if link.Mapping.Purpose == purpose && (book == 0 || link.Mapping.BookID == book) {
			out = append(out, link)
		}
	}
	return out
}

// payrollBooksOf 只保留指定账套的责任行。
func payrollBooksOf(rows []per.PrimaryBook, book int64) []per.PrimaryBook {
	var out []per.PrimaryBook
	for _, row := range rows {
		if row.BookID == book {
			out = append(out, row)
		}
	}
	return out
}

// sourceBounds 汇总工号、状态、依据、授权、组织版本和核算责任的全部变化日，借调另含父段门店的核算责任。
func (d *payrollData) sourceBounds(s *payrollSubject, a payrollAccount) []perroll.Window {
	bounds := d.identityBounds(s)
	bounds = d.permitBounds(bounds, s)
	for _, node := range d.batch.org.Nodes {
		// 任职组织换版时组织版本标识随之变化。
		if node.ID == uint32(s.segment.OrgID) {
			bounds = payrollAppend(bounds, orgfacts.Period{From: node.From, Until: node.Until})
		}
	}
	// 借调父段所在门店的核算换版落在支援期内时同样切片，逐片核对父段。
	return d.supportBounds(a.append(bounds), s)
}

// identityBounds 工号、在职状态和批准依据的起止日都是切片边界。
func (d *payrollData) identityBounds(s *payrollSubject) []perroll.Window {
	var bounds []perroll.Window
	for _, row := range d.facts.numbers[s.job.PersonID] {
		// 其他雇主的工号变化不影响当前雇佣的切片。
		if row.Namespace == s.job.EmployerKey {
			bounds = payrollAppend(bounds, payrollLife(row))
		}
	}
	for _, row := range d.facts.states[s.job.ID] {
		bounds = payrollAppend(bounds, payrollLife(row))
	}
	for _, row := range d.basis[s.segment.ID] {
		bounds = payrollAppend(bounds, payrollLife(row))
	}
	return bounds
}

// permitBounds 只取同一门店且工资组匹配的授权有效日，授权不完整时只切出获权区间。
func (d *payrollData) permitBounds(bounds []perroll.Window, s *payrollSubject) []perroll.Window {
	for _, permit := range d.batch.permits {
		// 不把工资组授权扩大至全店。
		if permit.matches(payrollStore(s.segment), s.segment.PayGroup) {
			bounds = payrollAppend(bounds, permit.Period)
		}
	}
	return bounds
}

// append 把历史主核算和当前账套汇总责任的起止日加入切片边界。
func (a payrollAccount) append(bounds []perroll.Window) []perroll.Window {
	for _, row := range a.primary {
		bounds = payrollAppend(bounds, row.Period)
	}
	for _, row := range a.current {
		bounds = payrollAppend(bounds, row.Period)
	}
	return bounds
}

// payrollAppend 只追加严格有效的半开期间，零长或非法记录不形成边界。
func payrollAppend(bounds []perroll.Window, span orgfacts.Period) []perroll.Window {
	if span.From == "" || span.Until != "" && span.From >= span.Until {
		return bounds
	}
	return append(bounds, perroll.Window{From: span.From, Until: span.Until})
}

// payrollRecord 限定可按业务日读取有效期的正式记录类型，生成实体不能添加方法。
type payrollRecord interface {
	*ent.HcmPerIdentifier | *ent.HcmPerTerm | *ent.HcmPerBasis | *ent.HcmPerSegment | *ent.HcmPerEmployment
}

// payrollLife 读取正式记录按业务日表示的实际有效期，开放止日保持为空。
func payrollLife[T payrollRecord](row T) orgfacts.Period {
	// 类型参数不能直接访问字段，逐类还原后统一按数据库日期换算。
	switch value := any(row).(type) {
	case *ent.HcmPerIdentifier:
		return rosterSpan(value.ValidFrom, value.ValidUntil)
	case *ent.HcmPerTerm:
		return rosterSpan(value.ValidFrom, value.ValidUntil)
	case *ent.HcmPerBasis:
		return rosterSpan(value.ValidFrom, value.ValidUntil)
		// 任职段和雇佣两类主档按同一口径读取。
	case *ent.HcmPerSegment:
		return rosterSpan(value.ValidFrom, value.ValidUntil)
	case *ent.HcmPerEmployment:
		return rosterSpan(value.ValidFrom, value.ValidUntil)
	}
	return orgfacts.Period{}
}

// payrollPartWindow 在组织事实与切片工具之间转换半开期间。
func payrollPartWindow(span orgfacts.Period) perroll.Window {
	return perroll.Window{From: span.From, Until: span.Until}
}

// payrollPeriod 在切片工具与组织事实之间转换半开期间。
func payrollPeriod(span perroll.Window) orgfacts.Period {
	return orgfacts.Period{From: span.From, Until: span.Until}
}

// payrollCovers 判断来源是否覆盖完整输出片，开放止日表示持续。
func payrollCovers(outer, part orgfacts.Period) bool {
	return outer.From <= part.From && (outer.Until == "" || part.Until != "" && outer.Until >= part.Until)
}

// payrollOverlaps 判断两个半开期间是否共享至少一个业务日。
func payrollOverlaps(a, b orgfacts.Period) bool {
	return (a.Until == "" || b.From < a.Until) && (b.Until == "" || a.From < b.Until)
}

// payrollBookRows 转换核算责任，保留汇总标记供工具排除。
func payrollBookRows(rows []per.PrimaryBook) []perroll.Book {
	out := make([]perroll.Book, 0, len(rows))
	for _, row := range rows {
		out = append(out, perroll.Book{ID: row.BookID, GroupOnly: row.GroupOnly, Period: payrollPartWindow(row.Period)})
	}
	return out
}

// payrollCovered 判断核算责任行中是否有一行完整覆盖本片。
func payrollCovered(rows []per.PrimaryBook, part orgfacts.Period) bool {
	for _, row := range rows {
		if payrollCovers(row.Period, part) {
			return true
		}
	}
	return false
}

// payrollBookIssue 核算重叠映射为重叠，其余缺版和无效均按缺版处理。
func payrollBookIssue(err error) string {
	if errors.Is(err, perroll.ErrOverlapBook) || errors.Is(err, orgfacts.ErrConflict) {
		return "OVERLAP"
	}
	return "MISSING_VERSION"
}

// payrollTime 把业务日换算为数据库日期参数，非法月份由入口校验拦截。
func payrollTime(day string) time.Time {
	parsed, _ := time.Parse(time.DateOnly, day)
	return parsed
}

// payrollStore 任职组织稳定编号就是授权门店键，不使用当前组织名称。
func payrollStore(segment *ent.HcmPerSegment) string {
	return payrollID(segment.OrgID)
}

// payrollID 所有数据库编号统一使用正十进制文本。
func payrollID[T ~int | ~int32 | ~int64 | ~uint32](value T) string {
	return fmt.Sprint(value)
}

// project 独立核对主核算与工作轴，不能把工作主号、权限放入原 basis_ids。
func (p PayrollMonth) project(post, parent PayPost, part perroll.Window) (PaySlice, error) {
	axes := activePay(p.Axes, part)
	evidence := activePay(post.Sources, part)
	origin := post.payOrigin(parent)
	if !validPayAxes(axes) || !post.partTerms(origin, evidence) {
		return PaySlice{}, perroll.ErrInvalidWindow
	}
	// 各轴和实付版本各自唯一且相互对应。
	rate, err := p.rate(part, payObject(axes, "PAY_BASIS"), origin)
	if err != nil {
		return PaySlice{}, err
	}
	r := PaySlice{Period: part, Segment: post.Number, Staff: payObject(axes, "STAFF"), Sources: axes, Parent: post.Parent}
	r.ParentSources = activePay(parent.Sources, part)
	if origin.Kind == "PART_TIME" && post.Parent != 0 && !parent.partTerms(origin, r.ParentSources) {
		return PaySlice{}, perroll.ErrInvalidWindow
	}
	return p.freezeSlice(post, rate, r, evidence), nil
}

// payOrigin 支援已与父段核过整期组合，是否按兼岗核组取决于实际派出岗。
func (post PayPost) payOrigin(parent PayPost) PayPost {
	if post.Kind == "SECONDMENT" {
		return parent
	}
	return post
}

// freezeSlice 摘要只含本片真正采用的版本，之后的换版不重算历史。
func (p PayrollMonth) freezeSlice(post PayPost, rate PayRate, r PaySlice, evidence []PayAxis) PaySlice {
	r.segmentID = post.ID
	r.FTE = payrollQuantity(post.FTE)
	r.PayID = rate.ID
	r.Share, r.Kind, r.Terms = post.Share, post.Kind, post.Terms
	r.CountFTE, r.CountPay = post.Kind != "SECONDMENT", post.Kind == "PRIMARY"
	// 非主岗仅跟随工作轴版本，不携带金额引用。
	if !r.CountPay {
		rate.AmountID = 0
	}
	for _, a := range evidence {
		if a.Name != "SCOPE" {
			r.BasisIDs = append(r.BasisIDs, a.ID)
		}
	}
	// 保留完整来源，不把其他片的批准号混入。
	r.Sources = append(r.Sources, evidence...)
	r.Digest = orgDigest("paySlice", p.Tenant, p.Book, p.Job, p.Employment, post.ID, post.Share, r, rate)
	return r
}
