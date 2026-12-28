// 单片先按历史主核算归组，再核门店授权与当前账套范围；获权片的来源批准、实际生效、待核和重叠独立核对。
package directory

import (
	"errors"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// payrollSlice 汇集一个输出片的独立核对结果。
type payrollSlice struct {
	data    *payrollData    // 批量事实
	subject *payrollSubject // 当前任职及雇佣
	part    orgfacts.Period // 月内有限切片
	account payrollAccount  // 本门店的核算范围
	// 以下为本片核对后固定的实际来源和结论。
	staff      *ent.HcmPerIdentifier // 本片工号
	state      *ent.HcmPerTerm       // 本片在职状态
	basis      []*ent.HcmPerBasis    // 本片有效批准依据
	parent     *ent.HcmPerSegment    // 获权且核实的实际父段
	bookErr    error                 // 核算异常
	bookID     int64                 // 实际唯一主核算账套，无法唯一确定时为零
	issues     []string              // 本片全部受控问题
	proofs     []string              // 本片依赖摘要
	orgVersion string                // 首日组织版本标识
}

// run 先划定本组再核可见性；隐藏片只标记不完整，不留下字段、问题或计数。
func (c *payrollSlice) run() {
	if !c.grouped() {
		return
	}
	if !c.visible() {
		c.data.batch.incomplete = true
		return
	}
	c.checkFacts()
	c.checkParent()
	c.emit()
}

// grouped 本片的历史主核算必须唯一等于拟核账套，其他主账套的片不进入本组。
func (c *payrollSlice) grouped() bool {
	id, err := perroll.Primary(payrollPartWindow(c.part), payrollBookRows(c.account.primary))
	// 唯一主核算即拟核账套时正常归组。
	if err == nil {
		c.bookID = id
		return id == c.data.batch.target
	}
	return c.groupedAbnormal(err)
}

// groupedAbnormal 主核算缺失、重叠或无法展开时，拟核账套自身仍涉及本片的才留在本组并报告异常，其余缺口只按归属标记整组。
func (c *payrollSlice) groupedAbnormal(err error) bool {
	if c.account.mainErr != nil {
		err = c.account.mainErr
	}
	id, own := perroll.Primary(payrollPartWindow(c.part), payrollBookRows(c.account.target))
	// 拟核账套映射完全缺失的片不出行、不暴露原单；缺口归拟核账套自身来源段时只标记整组不完整。
	if errors.Is(own, perroll.ErrMissingBook) {
		c.ownGap()
		return false
	}
	c.bookErr, c.bookID = err, id
	return true
}

// ownGap 无主核算的缺口属于拟核账套自身来源段时只标记整组不完整：任职段源自拟核账套时整段无覆盖也保守阻断，
// 同一任职段在本月另有拟核账套的主核算责任同样阻断；源自其他账套且段内没有任何拟核账套责任的缺口归属其他主核算账套，不影响其正常片。
func (c *payrollSlice) ownGap() {
	// 任职段由拟核账套办理却整段无主核算，属本组自身缺口；缺口片不留下字段、问题或计数。
	if c.subject.segment.OriginBookID == c.data.batch.target {
		c.data.batch.incomplete = true
		return
	}
	for _, row := range c.account.target {
		// 责任期与任职片相交即为本组自身来源段，缺口片不留下字段、问题或计数。
		if payrollOverlaps(row.Period, c.subject.span) {
			c.data.batch.incomplete = true
			return
		}
	}
}

// visible 同一份完整授权和当前账套核算范围必须同时覆盖整片，缺一即不可见。
func (c *payrollSlice) visible() bool {
	return c.data.permitted(c.subject.segment, c.part) && c.data.reflected(c.account, c.part)
}

// permitted 按同一门店、工资组和授权有效日判断任职片是否可见，不裁剪出部分期间。
func (d *payrollData) permitted(segment *ent.HcmPerSegment, part orgfacts.Period) bool {
	store := payrollStore(segment)
	for _, permit := range d.batch.permits {
		if permit.matches(store, segment.PayGroup) && payrollCovers(permit.Period, part) {
			return true
		}
	}
	return false
}

// reflected 当前账套的核算范围必须覆盖整片：拟核账套按主核算，其他账套只按已获权汇总。
func (d *payrollData) reflected(a payrollAccount, part orgfacts.Period) bool {
	if d.batch.Actor.BookID == d.batch.target {
		return payrollCovered(a.target, part)
	}
	return payrollCovered(a.current, part)
}

// checkFacts 获权片的资料问题一次收集，不因首个异常提前返回。
func (c *payrollSlice) checkFacts() {
	c.checkPerson()
	c.checkIdentity()
	c.checkBasis()
	c.checkSources()
	c.checkAwait()
	c.checkBook()
	c.checkOverlap()
	c.checkOrgVersion()
}

// checkPerson 人员档案必须真实存在且未合并停用。
func (c *payrollSlice) checkPerson() {
	if person := c.subject.person; person == nil || person.State != "ACTIVE" {
		c.issue("MISSING_VERSION")
	}
}

// checkIdentity 工号和在职状态分别核对，缺失与重叠可同时报告。
func (c *payrollSlice) checkIdentity() {
	s := c.subject
	staff, count := payrollCovering(payrollStaffNumbers(c.data.facts.numbers[s.job.PersonID], s.job.EmployerKey), c.part)
	c.staff = staff
	c.axisIssue(count)
	c.state, count = payrollCovering(c.data.facts.states[s.job.ID], c.part)
	c.axisIssue(count)
}

// payrollCovering 统计完整覆盖本片的有效行，多行即重叠；返回首行供冻结来源。
func payrollCovering[T *ent.HcmPerIdentifier | *ent.HcmPerTerm](rows []T, part orgfacts.Period) (T, int) {
	var first T
	count := 0
	for _, row := range rows {
		if payrollCovers(payrollLife(row), part) {
			count++
			// 首行用于冻结来源，其余命中只计数。
			if first == nil {
				first = row
			}
		}
	}
	return first, count
}

// payrollStaffNumbers 只取同一雇主命名空间的工号，其他公司的工号不参与核对。
func payrollStaffNumbers(rows []*ent.HcmPerIdentifier, namespace string) []*ent.HcmPerIdentifier {
	out := make([]*ent.HcmPerIdentifier, 0, len(rows))
	for _, row := range rows {
		if row.Namespace == namespace {
			out = append(out, row)
		}
	}
	return out
}

// axisIssue 单值轴缺版与多项重叠分别映射为受控代码。
func (c *payrollSlice) axisIssue(count int) {
	if count == 0 {
		c.issue("MISSING_VERSION")
		return
	}
	if count > 1 {
		c.issue("OVERLAP")
	}
}

// checkBasis 使用本片全部有效依据核对缺版、重叠及成本守恒。
func (c *payrollSlice) checkBasis() {
	s := c.subject
	c.basis = payrollActive(c.data.basis[s.segment.ID], c.part)
	err := perstore.CheckPayrollBasis(s.job, c.originalAssignment(), c.basis)
	// 成本、重叠和其余缺版分别映射为受控代码。
	switch {
	case errors.Is(err, perstore.ErrPayrollCost):
		c.issue("COST_UNBALANCED")
	case errors.Is(err, perstore.ErrPayrollOverlap):
		c.issue("OVERLAP")
	case err != nil || !c.data.opening.Matches(c.basis, c.data.effects[s.segment.RevisionID]) || !c.data.current.Matches(c.basis, c.data.effects[s.segment.RevisionID]):
		c.issue("MISSING_VERSION")
	}
}

// payrollActive 只保留完整覆盖本片的批准依据，依据换版只拆输出行。
func payrollActive(rows []*ent.HcmPerBasis, part orgfacts.Period) []*ent.HcmPerBasis {
	out := make([]*ent.HcmPerBasis, 0, len(rows))
	for _, row := range rows {
		if payrollCovers(payrollLife(row), part) {
			out = append(out, row)
		}
	}
	return out
}

// checkSources 逐项核验本片采用的雇佣、任职、人员和依据来源。
func (c *payrollSlice) checkSources() {
	s := c.subject
	c.checkSource(s.job.RevisionID, s.job.OriginBookID)
	c.checkSource(s.segment.RevisionID, s.segment.OriginBookID)
	if s.person != nil {
		c.checkSource(s.person.RevisionID, s.person.OriginBookID)
	}
	for _, row := range c.basis {
		// 循环只做内存核对，依据的批准修订已在取数阶段批量加载。
		c.checkSource(row.RevisionID, row.OriginBookID)
	}
	c.checkIdentities()
}

// checkIdentities 工号和在职状态的批准修订同样须已批准并实际生效。
func (c *payrollSlice) checkIdentities() {
	if c.staff != nil {
		c.checkSource(c.staff.RevisionID, c.staff.OriginBookID)
	}
	if c.state != nil {
		c.checkSource(c.state.RevisionID, c.state.OriginBookID)
	}
}

// checkSource 分别核对原单存在、账套关联、批准状态和真实生效凭证。
func (c *payrollSlice) checkSource(id, book int64) {
	revision := c.data.revisions[id]
	// 原单缺失或来自其他办理账套均不能采用。
	if revision == nil || revision.BookID != book {
		c.issue("MISSING_VERSION")
		return
	}
	if revision.ApprovalState != "APPROVED" {
		c.issue("PENDING")
	}
	c.checkEffect(revision)
}

// checkEffect 已批准的原单必须恰有一个同账套的实际生效凭证，待核原单没有凭据属正常。
func (c *payrollSlice) checkEffect(revision *ent.HcmRevision) {
	effects := c.data.effects[revision.ID]
	// 未批准原单尚未生效，不重复报告缺版。
	if len(effects) != 1 {
		if revision.ApprovalState == "APPROVED" {
			c.issue("MISSING_VERSION")
		}
		return
	}
	if effects[0].BookID != revision.BookID {
		c.issue("MISSING_VERSION")
	}
}

// checkAwait 独立排查尚未办结的原单，不能只看已生效段引用的原单。
func (c *payrollSlice) checkAwait() {
	s := c.subject
	if c.data.awaiting(s.segment.SegmentNo, s.job.EmploymentNo, c.data.batch.span.Until) {
		c.issue("PENDING")
	}
}

// awaiting 本月内生效的待核原单只要指向本片任职段或雇佣即阻止采用。
func (d *payrollData) awaiting(segment, job, until string) bool {
	return payrollBefore(d.awaitSegments[segment], until) || payrollBefore(d.awaitJobs[job], until)
}

// payrollBefore 存在早于工资月末日的生效首日即命中，未知日期保守按命中处理。
func payrollBefore(days []string, until string) bool {
	for _, day := range days {
		if day == "" || day < until {
			return true
		}
	}
	return false
}

// checkBook 本片历史主核算异常按重叠和缺版分别报告，正常片已由分组固定唯一账套。
func (c *payrollSlice) checkBook() {
	if c.bookErr != nil {
		c.issue(payrollBookIssue(c.bookErr))
	}
}

// checkOverlap 同雇佣同份额的非借调段重叠时，仅报告双方均获权且同属本组的问题。
func (c *payrollSlice) checkOverlap() {
	segment := c.subject.segment
	if segment.Kind == "SECONDMENT" {
		return
	}
	key := payrollShare{segment.EmploymentID, segment.ShareKey}
	for _, other := range c.data.shares[key] {
		// 隐藏的或属于其他主账套的另一段不进入问题清单，避免通过问题码泄露。
		if other.ID != segment.ID && c.overlapping(other) {
			c.issue("OVERLAP")
		}
	}
}

// overlapping 另一正式段须与本片实际相交，且同属本组并对当前授权可见。
func (c *payrollSlice) overlapping(other *ent.HcmPerSegment) bool {
	part := c.part
	return payrollOverlaps(payrollLife(other), part) && c.data.permitted(other, part) && c.data.attributed(other, part)
}

// attributed 判断任职片的历史主核算是否唯一等于拟核账套。
func (d *payrollData) attributed(segment *ent.HcmPerSegment, part orgfacts.Period) bool {
	account := d.account(uint32(segment.OrgID), part.From)
	id, err := perroll.Primary(payrollPartWindow(part), payrollBookRows(account.primary))
	return err == nil && id == d.batch.target
}

// accounted 父段必须同时具备拟核账套的主核算范围和当前账套的可见范围。
func (d *payrollData) accounted(segment *ent.HcmPerSegment, part orgfacts.Period) bool {
	if !d.attributed(segment, part) {
		return false
	}
	return d.reflected(d.account(uint32(segment.OrgID), part.From), part)
}

// checkOrgVersion 组织版本必须取本片首日的 hcm_org_version 标识。
func (c *payrollSlice) checkOrgVersion() {
	org := c.data.batch.org
	view, err := orgperiod.At(org.Nodes, org.Root, c.part.From)
	node, ok := view[uint32(c.subject.segment.OrgID)]
	if err != nil || !ok || node.Version <= 0 || node.Status != "ON" {
		c.issue("MISSING_VERSION")
		return
	}
	c.orgVersion = payrollID(node.Version)
	c.proof("org", node.ID, node.Version, node.From, node.Until)
}

// checkParent 借调父段缺失按缺版报告，未获权的父段不暴露原段号，只标记整组不完整。
func (c *payrollSlice) checkParent() {
	segment := c.subject.segment
	if segment.Kind != "SECONDMENT" {
		return
	}
	if segment.ParentID == nil {
		c.issue("MISSING_VERSION")
		return
	}
	parent := c.data.parents[*segment.ParentID]
	// 父段记录不存在或已被替代都属于资料缺版。
	if parent == nil {
		c.issue("MISSING_VERSION")
		return
	}
	c.checkVisibleParent(parent)
}

// checkVisibleParent 先核可见性和账套范围，再核父段事实，避免隐藏父段通过问题码泄露。
func (c *payrollSlice) checkVisibleParent(parent *ent.HcmPerSegment) {
	if !c.data.permitted(parent, c.part) || !c.data.accounted(parent, c.part) {
		c.data.batch.incomplete = true
		return
	}
	c.checkParentFacts(parent)
}

// checkParentFacts 父段须属于同一雇佣、覆盖本片，且原单已批准并实际生效。
func (c *payrollSlice) checkParentFacts(parent *ent.HcmPerSegment) {
	segment := c.subject.segment
	// 父段只能引用同一雇佣的实际派出段。
	if parent.EmploymentID != segment.EmploymentID || !payrollCovers(payrollLife(parent), c.part) {
		c.issue("MISSING_VERSION")
		return
	}
	c.parent = parent
	c.checkSource(parent.RevisionID, parent.OriginBookID)
}

// issue 只记录约定的受控问题代码，同片重复来源不会放大问题清单。
func (c *payrollSlice) issue(code string) {
	if slices.Contains(payrollIssues, code) && !slices.Contains(c.issues, code) {
		c.issues = append(c.issues, code)
	}
}

// payObject 仅在验证了唯一来源后按轴取值。
func payObject(rows []PayAxis, name string) string {
	for _, v := range rows {
		if v.Name == name {
			return v.Value
		}
	}
	return ""
}

// validPayAxes 工作主号和三个必需期间轴不能以旧段字段推定。
func validPayAxes(rows []PayAxis) bool {
	return completeSources(rows, []string{"STAFF", "STATUS", "RELATION", "PAY_BASIS"})
}

// completeSources 除按中心分行的已核成本外，每一类须且仅须一份。
func completeSources(rows []PayAxis, required []string) bool {
	seen := map[string]bool{}
	costs := map[string]bool{}
	for _, v := range rows {
		if !v.valid() || !slices.Contains(required, v.Name) {
			return false
		}
		// 成本守恒由正式依据核对器验证，本处禁止同一中心重复。
		if v.Name == "COST" {
			if costs[v.Value] {
				return false
			}
			costs[v.Value] = true
		} else if seen[v.Name] {
			return false
		}
		seen[v.Name] = true
	}
	return len(seen) == len(required)
}

// valid 严格要求原单、行号、版本和规范摘要。
func (v PayAxis) valid() bool {
	return v.ID > 0 && v.Version > 0 && v.Revision > 0 && v.Value != "" && payrollExportDigest(v.Digest)
}

// covered 原段各类核准依据、六项责任及授权交集均不可缺。
func (post PayPost) covered(rows []PayAxis) bool {
	required := []string{"ORG", "POSITION", "QUOTA", "PAY_GROUP", "EMPLOYER", "PAYOR", "WORKSITE", "OPERATOR", "DECLARANT", "LEGAL", "COST", "SCOPE"}
	if post.ID <= 0 || post.Number == "" || post.Share == "" || payrollQuantity(post.FTE) == "" || !completeSources(rows, required) {
		return false
	}
	// 工资组合必须来自同一批准来源。
	return payObject(rows, "PAY_GROUP") == post.Terms.Group && payObject(rows, "PAYOR") == post.Terms.Payor
}

// rate 核准待遇按真实工作查出，缺一天、同时两版或工资组合不符都阻断。
func (p PayrollMonth) rate(part perroll.Window, key string, post PayPost) (PayRate, error) {
	var found PayRate
	for _, v := range p.Rates {
		if !coversPay(v.Period, part) {
			continue
		}
		if found.ID != 0 {
			return PayRate{}, perstore.ErrPayrollOverlap
		}
		found = v
	}
	// 不能用首条或最新一条补足交界空档。
	if found.ID < 1 || found.AmountID < 1 || found.Revision < 1 || payrollID(found.ID) != key || !post.acceptsRate(found.Terms) {
		return PayRate{}, perstore.ErrPayrollMissing
	}
	return found, nil
}

// acceptsRate 主岗须完整对应工作待遇。兼岗单独核准，不再向它分发金额。
func (post PayPost) acceptsRate(terms PayTerms) bool {
	return terms.valid() && (post.Kind == "PART_TIME" || terms == post.Terms)
}

// partTerms 兼岗及其支援必须从各自生效的组合取得单位、币种和发薪方。
func (post PayPost) partTerms(origin PayPost, rows []PayAxis) bool {
	if origin.Kind != "PART_TIME" {
		return post.covered(rows)
	}
	if !post.Terms.valid() || !post.covered(rows) {
		return false
	}
	for _, v := range rows {
		if v.Name == "PAY_GROUP" {
			return v.Currency == post.Terms.Currency && v.Unit == post.Terms.Unit
		}
	}
	return false
}
