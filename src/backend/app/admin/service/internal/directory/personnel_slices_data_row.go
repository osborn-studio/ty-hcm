// 单片投影只使用本片已获权的实际来源，行摘要冻结全部输出字段、段和雇佣版本及采用依据。
package directory

import (
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// payrollDigestTag 行摘要的用途标记，与名册行键和其他用途隔离。
const payrollDigestTag = "PersonnelPayrollRow"

// payrollKinds 统计工具接受的任职类型。
var payrollKinds = []string{"PRIMARY", "PART_TIME", "SECONDMENT"}

// emit 先汇总获权问题码；缺少统计身份的片只保留问题并标记不完整，其余形成受控行。
func (c *payrollSlice) emit() {
	// 份额数量问题先于汇总进入整组清单：缺值、非法值及与获权父段不一致都以受控缺版阻止整组采用。
	c.checkQuantities()
	c.collect()
	if !c.identified() {
		c.data.batch.incomplete = true
		return
	}
	c.freeze()
	row := c.row()
	slices.Sort(c.proofs)
	// 行摘要覆盖全部输出字段、段和雇佣版本、负载字段及采用依据。
	row.Digest = orgDigest(payrollDigestTag, payrollFields(row), c.proofs)
	// 快照请求同时冻结本片真实段、依据和原单，普通预览不增加采集开销。
	c.collectExport(row)
	batch := c.data.batch
	batch.sources = append(batch.sources, row.Digest)
	batch.sources = append(batch.sources, c.proofs...)
	batch.items = append(batch.items, row)
}

// collect 本片受控问题码进入整组清单，同一代码只保留一次。
func (c *payrollSlice) collect() {
	batch := c.data.batch
	for _, code := range c.issues {
		if !slices.Contains(batch.issues, code) {
			batch.issues = append(batch.issues, code)
		}
	}
}

// identified 统计所需的人员、雇佣、任职段、份额和类型必须齐全。
func (c *payrollSlice) identified() bool {
	segment, job, person := c.subject.segment, c.subject.job, c.subject.person
	return person != nil && person.PersonNo != "" && job.EmploymentNo != "" && segment.SegmentNo != "" &&
		segment.ShareKey != "" && slices.Contains(payrollKinds, segment.Kind)
}

// row 形成受控行，实际段首末日与月内片首末日分别计算。
func (c *payrollSlice) row() *api.PersonnelPayrollRow {
	segment, job := c.subject.segment, c.subject.job
	life := payrollLife(segment)
	row := &api.PersonnelPayrollRow{EmploymentNo: job.EmploymentNo, SegmentNo: segment.SegmentNo, Kind: segment.Kind,
		Company: job.EmployerKey, Store: payrollStore(segment), Worksite: segment.WorksiteKey, OrgId: payrollID(segment.OrgID),
		OrgVersion: c.orgVersion, Position: segment.PositionKey, Share: segment.ShareKey, Fte: segment.Fte,
		PayGroup: segment.PayGroup, Payor: segment.PayorKey, Currency: segment.Currency, First: life.From, Last: payrollLast(life),
		MonthFirst: c.part.From, MonthLast: payrollLast(c.part), NonPayable: segment.Kind == "SECONDMENT" || len(c.issues) > 0}
	c.fillRow(row)
	return row
}

// fillRow 补齐人员、工号、获权父段和原单等可空引用。
func (c *payrollSlice) fillRow(row *api.PersonnelPayrollRow) {
	if person := c.subject.person; person != nil {
		row.PersonNo = person.PersonNo
	}
	if c.staff != nil {
		row.StaffNo = c.staff.ValueKey
	}
	// 未获权的父段不带出原段号。
	if c.parent != nil {
		row.ParentSegment = c.parent.SegmentNo
	}
	c.fillRowOrigin(row)
}

// fillRowOrigin 原单引用只来自本段已核实的生效修订，账套为唯一主核算的拟核账套。
func (c *payrollSlice) fillRowOrigin(row *api.PersonnelPayrollRow) {
	revision := c.data.revisions[c.subject.segment.RevisionID]
	if revision != nil {
		row.CaseId, row.RevisionId, row.ApprovalVersion = payrollID(revision.CaseID), payrollID(revision.ID), payrollID(revision.RevisionNo)
	}
	if c.bookID > 0 {
		row.BookId = payrollID(c.bookID)
	}
}

// payrollLast 将有限半开期间还原为含当天的末日，开放期间留空。
func payrollLast(span orgfacts.Period) string {
	last, err := per.InclusiveLast(span)
	if err != nil {
		return ""
	}
	return last
}

// payrollFields 按固定顺序列出参与行摘要的全部输出字段，不含摘要自身和计薪标记。
func payrollFields(row *api.PersonnelPayrollRow) []string {
	return []string{row.PersonNo, row.StaffNo, row.EmploymentNo, row.SegmentNo, row.Kind, row.Company, row.Store, row.Worksite,
		row.OrgId, row.OrgVersion, row.Position, row.Share, row.Fte, row.PayGroup, row.Payor, row.Currency, row.First, row.Last,
		row.MonthFirst, row.MonthLast, row.ParentSegment, row.CaseId, row.RevisionId, row.ApprovalVersion, row.BookId}
}

// freeze 冻结本片采用的段和雇佣版本、负载字段与采用依据，隐藏来源不进入摘要。
func (c *payrollSlice) freeze() {
	c.freezeFacts()
	c.freezeIdentities()
	for _, row := range c.basis {
		c.proof("basis", row.ID, row.Kind, row.ObjectKey, row.SourceVersion, row.Digest, row.RevisionID, payrollLife(row))
	}
	// 每个采用来源的原单版本和实际生效凭证都进入摘要。
	for _, id := range c.sourceIDs() {
		c.proofOrigin(id)
	}
	c.freezeParent()
}

// freezeFacts 任职段和雇佣的版本连同负载所需的任职字段一并进入摘要。
func (c *payrollSlice) freezeFacts() {
	segment, job := c.subject.segment, c.subject.job
	c.proof("segment", segment.ID, segment.Version, segment.SegmentNo, segment.Kind, segment.OrgID, segment.ParentID, segment.WorksiteKey,
		segment.PositionKey, segment.QuotaKey, segment.ShareKey, segment.Fte, segment.PayGroup, segment.PayorKey, segment.Currency,
		segment.ProofRef, payrollLife(segment), segment.RevisionID)
	c.proof("job", job.ID, job.Version, job.EmploymentNo, job.EmployerKey, job.RelationKind, payrollLife(job), job.RevisionID)
	c.proof("book", c.data.batch.target)
}

// freezeIdentities 人员、工号和在职状态的版本进入摘要。
func (c *payrollSlice) freezeIdentities() {
	if person := c.subject.person; person != nil {
		c.proof("person", person.ID, person.Version, person.PersonNo, person.RevisionID)
	}
	if c.staff != nil {
		c.proof("staff", c.staff.ID, c.staff.Version, c.staff.ValueKey, payrollLife(c.staff), c.staff.RevisionID)
	}
	if c.state != nil {
		c.proof("state", c.state.ID, c.state.ValueKey, payrollLife(c.state), c.state.RevisionID)
	}
}

// freezeParent 仅获权且核实的父段进入摘要，隐藏父段不得回填。
func (c *payrollSlice) freezeParent() {
	if c.parent == nil {
		return
	}
	parent := c.parent
	c.proof("parent", parent.ID, parent.Version, parent.SegmentNo, parent.EmploymentID, payrollLife(parent), parent.RevisionID)
	c.proofOrigin(parent.RevisionID)
}

// proofOrigin 冻结一个原单的版本、批准状态和全部实际生效凭证。
func (c *payrollSlice) proofOrigin(id int64) {
	if revision := c.data.revisions[id]; revision != nil {
		c.proof("revision", revision.ID, revision.Version, revision.CaseID, revision.RevisionNo, revision.ApprovalState)
	}
	// 重复凭据不会被覆盖，全部进入摘要。
	for _, effect := range c.data.effects[id] {
		c.proof("effect", effect.ID, effect.RevisionID, effect.SourceVersion, effect.Digest, effect.ExecutionID)
	}
}

// sourceIDs 汇总本片采用的全部来源修订，按修订号排序去重。
func (c *payrollSlice) sourceIDs() []int64 {
	ids := []int64{c.subject.job.RevisionID, c.subject.segment.RevisionID}
	if rev := c.data.returns[c.subject.segment.ID]; rev > 0 {
		ids = append(ids, rev)
	}
	for _, row := range c.basis {
		ids = append(ids, row.RevisionID)
	}
	if c.staff != nil {
		ids = append(ids, c.staff.RevisionID)
	}
	if c.state != nil {
		ids = append(ids, c.state.RevisionID)
	}
	// 人员档案与雇佣、任职属于不同的原单。
	if person := c.subject.person; person != nil {
		ids = append(ids, person.RevisionID)
	}
	return payrollUnique(ids)
}

// proof 只保留不可逆的依赖摘要，重复引用只记录一次。
func (c *payrollSlice) proof(values ...any) {
	digest := orgDigest(values)
	if !slices.Contains(c.proofs, digest) {
		c.proofs = append(c.proofs, digest)
	}
}
