// 异动审批和生效都复核相同雇佣、同一主职、属性前段与已核准的锁期。
package directory

import (
	"errors"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	// 复用业务期间和核算约束。
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// termChange 仅在持有企业锁的当前事务中使用。
type termChange struct {
	post            *ent.HcmPerPostVersion // 本次事务已核实的接收岗位及部门
	relocated       *ent.HcmPerSegment     // 同日先办完调店时，独立调薪须再核新店和新岗
	sourceZone      string                 // 已核实原主账的业务时区。
	salary          *moveSalary            // 只在直接调薪时加载原待遇和密封引用。
	subject         string                 // 直接异动锁内还原的正式人员键。
	originalCase    *int64                 // 已核准被更正的原单
	correction      *identityChange        // 身份纠错的全部锁内依据
	access          *exitSources           // 离职来源
	leaving         *transferChange        // 离职复用关联合同截止核验
	transfer        *transferChange        // 调动双侧实际依赖
	end             *endFacts              // 提前结束的计划与受阻依据
	endResubmit     bool                   // 退回或撤回后新稿已正式提交过，首次提交日保持不变。
	*approvalTicket                        // 受理及权限
	// 核准后仍须核验的实际业务对象。
	q        perstore.Lookup       // 服务端核验的查询
	proof    perstore.TermProof    // 原批准行
	source   *ent.HcmPerPolicy     // 原始版本
	job      *ent.HcmPerEmployment // 指定雇佣
	segment  *ent.HcmPerSegment    // 当期正式主职
	previous *ent.HcmPerTerm       // 仅关闭该属性前段
	digest   string                // 送审前身份与原件核验
}

// loadTerm 未接通的核准来源、锁期和组织范围不能自动放行。
func (t *approvalTicket) loadTerm() (*termChange, error) {
	q, err := t.termLookup()
	if err != nil {
		return nil, err
	}
	return t.termForSource(q)
}

// termForSource 按已登记来源选择正式或兼容读取路径，不混用旧外部核准件。
func (t *approvalTicket) termForSource(q perstore.Lookup) (*termChange, error) {
	// 正式离职建单按受控发单来源核对原件；合拆首次建单只按双方永久号重建归属。
	if t.body.IssuedExit != "" {
		return t.reviewIssuedExit(q)
	}
	if t.body.Pair != nil {
		return t.loadRecordPair(q)
	}
	// 提前结束按同一规则重算任职期间，不借用旧属性来源。
	if t.body.Term != nil && endAssignment(t.body.Term.Axis) {
		return t.readAssignmentEnd(q)
	}
	if t.formalTermSource() {
		return t.readFormalTerm(q)
	}
	return t.readLegacyTerm(q)
}

// formalTermSource 新原单以本修订和当前工作为依据，不读取旧外部批准件。
func (t *approvalTicket) formalTermSource() bool {
	return t.relationMove() || t.body.AssignmentDept != "" || t.body.Selection != nil || t.directMove()
}

// readFormalTerm 按关系、分配、选岗和直调的固定顺序读取当前原件。
func (t *approvalTicket) readFormalTerm(q perstore.Lookup) (*termChange, error) {
	switch {
	case t.relationMove():
		return t.readRelation(q)
	case t.body.AssignmentDept != "":
		return t.readAssignment(q)
	case t.body.Selection != nil:
		return t.readSelection(q)
	}
	return t.readMove(q)
}

// readLegacyTerm 旧修订保留原核准来源，正式受理不借用它。
func (t *approvalTicket) readLegacyTerm(q perstore.Lookup) (*termChange, error) {
	proof, row, err := t.readTermOrigin(q)
	if err != nil {
		return nil, err
	}
	// 新建和重验原件都不能将其他工作的核准目标带入当前工作锁。
	if p := t.body.Term; p.Job != "" && (p.Job != proof.Job || p.Company != proof.Company) {
		return nil, roles.ErrConflict
	}
	v := &termChange{approvalTicket: t, q: q, proof: proof, source: row}
	return v.reviewTerm()
}

// reviewTerm 只在来源和当期核算依据均有效时生成摘要。
func (v *termChange) reviewTerm() (*termChange, error) {
	row := v.source
	check, err := v.q.TermPeriod(v.ctx, v.Tx.Client(), v.proof)
	if err != nil {
		return nil, err
	}

	// 先确认原店主职与核算账套。
	if err = v.reviewOriginal(); err != nil {
		return nil, err
	}
	v.digest = orgDigest(row.ID, row.Digest, row.ApprovalRef, check, v.job, v.segment, v.previous)
	return v.reviewKind()
}

// reviewKind 按业务类型冻结补充依据。
func (v *termChange) reviewKind() (*termChange, error) {
	if c := v.correction; c != nil {
		v.digest = orgDigest(v.digest, c.digest)
	}
	if x := v.leaving; x != nil {
		v.digest = orgDigest(v.digest, x.originalEvidence(), x.basis, x.exit)
		// 替代只冻结离职原件。授权清单在持锁时随实际有效期重算，不能当成离职内容。
		if v.access != nil && v.body.Replacement == nil {
			v.digest = orgDigest(v.digest, v.access.links, v.access.revoke)
		}
	}
	// 非离职表单继续核对两侧任职。
	if additionalAssignment(v.proof.Axis) {
		return v, v.reviewAdditional()
	}
	if v.proof.Target != nil {
		if err := v.reviewTransfer(); err != nil {
			return nil, err
		}
		return v, v.reviewRegisteredTransfer()
	}
	return v, v.reviewGrade()
}

// reviewGrade 职级目标也须与原单的工作和本人一致。
func (v *termChange) reviewGrade() error {
	if !v.registeredGrade() {
		return nil
	}
	return v.reviewMoveTarget()
}

// reviewMoveTarget 通过新入口登记的目标原件带有真实工作和人员键。
func (v *termChange) reviewMoveTarget() error {
	if err := v.moveSubject(); err != nil {
		return err
	}
	err := v.checkMoveDocket()
	if errors.Is(err, ErrConflict) {
		return roles.ErrConflict
	}
	return err
}

// reviewOriginal 调动另核对全部期间，普通异动只变更核准的属性。
func (v *termChange) reviewOriginal() error {
	if additionalAssignment(v.proof.Axis) {
		return v.additionalTarget()
	}
	if err := v.target(); err != nil {
		return err
	}
	// 异动必须在当前核算主账办理。
	if err := v.authority(); err != nil {
		return err
	}
	return v.reviewPurpose()
}

// reviewPurpose 只读取本业务类型的补充依据。
func (v *termChange) reviewPurpose() error {
	if v.proof.Resolution != nil {
		return v.reviewResolution()
	}
	if v.proof.Axis == "EXIT" {
		return v.reviewExit()
	}
	if v.proof.Target == nil {
		return v.previousTerm()
	}
	return nil
}

// targetJob 只有离职可提前截止固定期限雇佣，原期间须覆盖最后工作日且尚未办理离职。
func (v *termChange) targetJob() (*ent.HcmPerEmployment, error) {
	p, q := v.proof, v.q
	end := hcmperemployment.ValidUntilIsNil()
	if p.Axis == "EXIT" {
		// q.Day 为首个不在册日，原排他止日可等于它，但不能更早。
		end = hcmperemployment.And(hcmperemployment.ExitRefIsNil(), hcmperemployment.Or(end, hcmperemployment.ValidUntilGTE(q.Day)))
	}
	return v.Tx.HcmPerEmployment.Query().Where(hcmperemployment.TenantID(q.Tenant), hcmperemployment.EmploymentNo(p.Job),
		hcmperemployment.EmployerKey(p.Company), hcmperemployment.ValidFromLTE(q.Day), end).ForShare().Only(v.ctx)
}

// originalEnd 对照原段的精确止日或空上界，查验和落库均不得覆盖其他已排期间。
func originalEnd[P any](until *time.Time, open func() P, equal func(time.Time) P) P {
	if until == nil {
		return open()
	}
	return equal(*until)
}

// target 同一人另一雇佣不参与本次变动。
func (v *termChange) target() error {
	job, err := v.targetJob()
	if err != nil {
		return termLookupError(err)
	}
	// 已预约后续主职的情况不能直接覆盖。
	end := originalEnd(job.ValidUntil, hcmpersegment.ValidUntilIsNil, hcmpersegment.ValidUntil)
	seg, err := v.Tx.HcmPerSegment.Query().Where(hcmpersegment.TenantID(v.q.Tenant), hcmpersegment.EmploymentID(job.ID), hcmpersegment.Kind("PRIMARY"),
		hcmpersegment.ReplacedByIsNil(), hcmpersegment.ValidFromLTE(v.q.Day), end).ForShare().Only(v.ctx)
	if err != nil {
		return termLookupError(err)
	}
	v.job, v.segment = job, seg
	if v.salaryMove() && v.row != nil && seg.SegmentNo != v.body.Segment {
		return v.sameDayTransfer()
	}
	if fmt.Sprint(seg.OrgID) != v.proof.Store {
		return roles.ErrForbidden
	}
	return nil
}

// termLookupError 不向其他门店泄露关系是否存在。
func termLookupError(err error) error {
	if ent.IsNotFound(err) {
		return roles.ErrNotFound
	}
	return err
}

// authority 对照当期组织路径核对主核算，集团汇总无写入权。
func (v *termChange) authority() error {
	x := rosterSession{workSession: v.workSession}
	x.access.q.Tenant = v.q.Tenant
	if err := x.organization(); err != nil {
		return err
	}
	if err := x.books(); err != nil {
		return err
	}
	return v.checkBook(&x)
}

// checkBook 既要当日唯一核算，也要同一选账。
func (v *termChange) checkBook(x *rosterSession) error {
	span, err := per.BusinessPeriod(v.proof.Day, v.proof.Day)
	if err != nil {
		return err
	}
	a := orgfacts.Assignment{TenantID: v.Actor.TenantID, OrgID: uint32(v.segment.OrgID), Period: span}
	// 只接受核算主账，排除集团统计账。
	main, _ := x.bookPartitions()
	books, err := per.ExpandBooks(a, x.org, "HR", main)
	if err != nil {
		return roles.ErrConflict
	}
	for _, b := range books {
		if b.BookID == v.q.Book && b.Period == span && !b.GroupOnly {
			v.sourceZone = moveBookZone(main, b.BookID)
			return nil
		}
	}
	return roles.ErrForbidden
}

// previousTerm 已批准但未给出正式待遇依据时仅登记交接。
func (v *termChange) previousTerm() error {
	p, q := v.proof, v.q
	if p.Axis == "PAY_BASIS" && !v.salaryMove() {
		pay := per.PayTransfer{Instruction: q.Key, Authorized: v.ownerAllowed(), Approved: p.Proof != "", Proof: p.Proof, Basis: p.Value}
		if _, err := pay.Resolve(); err != nil {
			return err
		}
	}
	return v.lookupTerms()
}

// lookupTerms 只查询未被合法更正替代的属性段。
func (v *termChange) lookupTerms() error {
	p, q := v.proof, v.q
	rows, err := v.Tx.HcmPerTerm.Query().Where(hcmperterm.TenantID(q.Tenant), hcmperterm.EmploymentID(v.job.ID),
		hcmperterm.Axis(p.Axis), hcmperterm.ReplacedByIsNil()).ForShare().All(v.ctx)
	if err != nil {
		return err
	}
	// 没有正式版本也要防止覆盖已核准后续安排。
	w := perstore.TermWindow{Tenant: q.Tenant, Employment: v.job.ID, Axis: p.Axis, Value: p.Value, Day: p.Day}
	if p.Axis == "PAY_BASIS" && p.Value == "" {
		v.previous, err = w.PendingPay(rows)
	} else {
		v.previous, err = w.Previous(rows)
	}
	return err
}

// ownerAllowed 同一原经办人必须仍有调薪发起资格。
func (v *termChange) ownerAllowed() bool {
	m := v.me
	if v.row != nil {
		m = v.team.Members[v.Value.Owner.MemberID]
	}
	return v.permit(m, "entry", "submit", "DRAFT") && workActor(m).PersonKey == v.body.Owner
}

// termDigest 执行复验时使用原送审版本，不能把处理中的修订号混入。
func (t *approvalTicket) termDigest(version int64) (string, error) {
	v, err := t.loadTerm()
	if err != nil {
		return "", err
	}
	return v.frozenTerm(version)
}

// frozenTerm 只使用当前锁内的复核结果，无需反复读取批准原件。
func (v *termChange) frozenTerm(version int64) (string, error) {
	t := v.approvalTicket
	p := t.body
	if p.Digest != v.digest || orgDigest(p.Term) != orgDigest(v.proof) || p.Segment != v.approvedSegment() || p.Term.Company != t.record.CompanyKey {
		return "", ErrConflict
	}
	// 在途的调动和原职属性不允许互相覆盖。
	t.body.SourceSystem = "PER_TERM"
	if t.row.FlowRuleID == nil {
		if err := v.checkPending(); err != nil {
			return "", err
		}
	}
	digest := orgDigest(t.Value.Owner, t.row.ID, version, t.fixed.row.ID, t.fixed.rule, p.entryPayload, v.digest)
	// 从送审起冻结岗位版本及所属部门，批准后变更须重新送审。
	if v.transfer != nil && v.transfer.post != nil {
		r := v.transfer.post
		digest = orgDigest(digest, r.ID, r.PolicyID, r.PositionID, r.DepartmentID, r.OrgVersionID)
	}
	return digest, nil
}

// checkPending 调动切换主职，原职上的异动必须先核清。其他独立属性仍可并行。
func (v *termChange) checkPending() error {
	t := v.approvalTicket
	q := t.Tx.HcmPerClaim.Query().Where(hcmperclaim.TenantID(v.q.Tenant), hcmperclaim.State("OPEN"),
		hcmperclaim.SourceSystem("PER_TERM"), hcmperclaim.SourceKeyHasPrefix(t.termPrefix()))
	if link := t.body.Replacement; link != nil && v.proof.Axis == "EXIT" {
		q.Where(hcmperclaim.RevisionIDNEQ(link.Revision))
	}
	if v.proof.Target == nil && v.proof.Axis != "EXIT" && v.correction == nil {
		q.Where(hcmperclaim.SourceKindIn(t.sourceKind(), "TRANSFER", "EXIT", "RESOLUTION"))
	}
	// 登记原单的工资组合互斥已由同一企业锁内的冲突矩阵核对。
	if err := v.filterParallelClaims(q); err != nil {
		return err
	}
	busy, err := q.Exist(t.ctx)
	if err == nil && busy {
		return ErrConflict
	}
	return err
}

// filterParallelClaims 双方都已登记的调店与调薪由 CheckDocket 核准组合冲突。
// 仅排除同人同工作经该矩阵检查过的对方修订，旧单及其他轴仍按来源拦截。
func (v *termChange) filterParallelClaims(q *ent.HcmPerClaimQuery) error {
	if v.owners == nil || v.owners.docket.Kind != "MOVE" {
		return nil
	}
	axis := "TRANSFER"
	if !v.salaryMove() {
		d := v.proof.Target
		if !v.registeredTransfer() || d.Company != v.job.EmployerKey || d.PayGroup != v.segment.PayGroup || v.body.Payroll != nil {
			return nil
		}
		axis = "PAY_BASIS"
	}
	// 排除范围只取本次锁内核实的在办单。
	var ids []int64
	err := v.Tx.HcmPerDocket.Query().Where(hcmperdocket.TenantID(v.q.Tenant), hcmperdocket.EmploymentID(v.job.ID), hcmperdocket.PersonID(v.job.PersonID),
		hcmperdocket.Kind("MOVE"), hcmperdocket.CompanyKey(v.job.EmployerKey), hcmperdocket.StageIn("PENDING", "APPROVING", "APPROVED", "BLOCKED", "CHECKING")).
		Select(hcmperdocket.FieldRevisionID).Scan(v.ctx, &ids)
	if err == nil && len(ids) != 0 {
		q.Where(hcmperclaim.Or(hcmperclaim.SourceKindNEQ(axis), hcmperclaim.RevisionIDNotIn(ids...)))
	}
	return err
}

// inspectTerm 锁期、授权或批准发生变化只能阻断，数据库故障必须原样返回。
func (t *entryExecution) inspectTerm() error {
	t.facts = EntryFacts{Service: true}
	if t.changesAmount() {
		if ok, err := t.salaryActors(); err != nil || !ok {
			return err
		}
	}
	// 未通过原人核对时不得进入待遇密文读取。
	v, err := t.loadTerm()
	if err == nil && t.body.Pair != nil {
		err = t.pair.approvedPair()
	}
	if errors.Is(err, roles.ErrNotFound) || errors.Is(err, roles.ErrConflict) || errors.Is(err, roles.ErrForbidden) || errors.Is(err, roles.ErrInvalid) {
		return nil
	}
	if err != nil {
		return err
	}
	t.term = v
	t.facts.Arrived, t.facts.Evidence = true, v.digest
	return nil
}
