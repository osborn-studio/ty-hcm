// 提前结束兼岗或支援，复用原审批、执行和企业锁。
package directory

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 提前结束的审批轴与编排阶段。
const (
	endPartAxis    = "END_PART"    // 兼岗提前结束
	endSupportAxis = "END_SUPPORT" // 支援提前结束
)

// endAssignment 提前结束不改变原任职类型，只把自然止日提前。
func endAssignment(axis string) bool { return axis == endPartAxis || axis == endSupportAxis }

// endAxis 按原段类型选择不改变任职类型的结束轴。
func endAxis(kind string) string {
	if kind == "SECONDMENT" {
		return endSupportAxis
	}
	return endPartAxis
}

// CreateAssignmentEnd 提前结束当前有效的兼岗或支援。
func (w Workflow) CreateAssignmentEnd(ctx context.Context, in *api.PersonnelAssignmentEndRequest) (*api.PersonnelApprovalReceipt, error) {
	if !validEnd(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	// 提前结束与原异动共用企业锁、请求号和唯一原单。
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), true, func(x *workSession) error {
		t, err := x.endTicketFor(in)
		if err != nil {
			return err
		}
		// 锁内完成幂等判断与原单登记。
		out, err = t.requestMove(in)
		return err
	})
	return out, err
}

// PreviewAssignmentEnd 只读核对原止日、所选末日及将退回的占用。
func (w Workflow) PreviewAssignmentEnd(ctx context.Context, in *api.PersonnelAssignmentEndRequest) (*api.PersonnelAssignmentEndPreview, error) {
	if !validEnd(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelAssignmentEndPreview
	// 预览与提交使用同一锁内复核，不留下任何登记或退额。
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), false, func(x *workSession) error {
		view, err := x.endPreviewFor(in)
		if err != nil {
			return err
		}
		out = view
		return nil
	})
	return out, err
}

// endTicketFor 先验原主职门店发起权，再定位目标段构造提前结束上下文。
func (x *workSession) endTicketFor(in *api.PersonnelAssignmentEndRequest) (*approvalTicket, error) {
	// 未获原店发起权时不查人员和任职段，避免泄露其是否存在。
	t, err := x.endPrecheck(in)
	if err != nil {
		return nil, err
	}
	seg, err := x.endSegment(in.EmploymentNo, in.SegmentNo)
	if err != nil {
		return nil, err
	}
	return x.endTicket(t, seg, in)
}

// endPrecheck 仅按目录对象对应的原主职门店核发起权，不读工作或任职段。
func (x *workSession) endPrecheck(in *api.PersonnelAssignmentEndRequest) (*approvalTicket, error) {
	store := x.entryStore(in.ObjectId)
	if x.me == nil || store == "" {
		return nil, ErrForbidden
	}
	t := x.endDraftTicket(in, store)
	if !t.endSourceAllowed() {
		return nil, ErrForbidden
	}
	return t, nil
}

// endDraftTicket 用原主职门店固定表单身份，供发起前权限核对。
func (x *workSession) endDraftTicket(in *api.PersonnelAssignmentEndRequest, store string) *approvalTicket {
	t := &approvalTicket{ticket: &ticket{workSession: x}}
	p := &perstore.TermProof{Axis: endPartAxis, Day: in.LastDay, Last: in.LastDay, Job: in.EmploymentNo, Segment: in.SegmentNo,
		Store: store, Book: fmt.Sprint(x.Actor.BookID), Service: "PER_ADDITIONAL", Authority: "LOCAL", Submitted: in.LastDay}
	p.Owner = x.me.Person
	t.body.entryPayload = entryPayload{Owner: x.me.Person, Store: store, Object: in.ObjectId, Key: rand.Text(), Version: in.ExpectedVersion, Term: p,
		Data: &api.PersonnelDraftData{ArrivalDate: &in.LastDay}}
	return t
}

// endPreviewFor 在锁内重算本次提前结束的预览。
func (x *workSession) endPreviewFor(in *api.PersonnelAssignmentEndRequest) (*api.PersonnelAssignmentEndPreview, error) {
	t, err := x.endTicketFor(in)
	if err != nil {
		return nil, err
	}
	v, err := t.loadTerm()
	if err != nil {
		return nil, err
	}
	return v.endPreview(), nil
}

// validEnd 只接受规范的工作、段、版本和含末日的日期。
func validEnd(in *api.PersonnelAssignmentEndRequest) bool {
	if in == nil || !per.TermReference(in.SegmentNo) || !validIntent(in, in.LastDay, in.LastDay) {
		return false
	}
	return orgText(in.Reason)
}

// endSegment 按工作定位当前未替代的兼岗或支援段。
func (x *workSession) endSegment(job, segment string) (*ent.HcmPerSegment, error) {
	jobID, err := x.Tx.HcmPerEmployment.Query().Where(j.TenantID(int64(x.Actor.TenantID)), j.EmploymentNo(job)).OnlyID(x.ctx)
	if err != nil {
		return nil, termLookupError(err)
	}
	row, err := x.Tx.HcmPerSegment.Query().Where(s.TenantID(int64(x.Actor.TenantID)), s.EmploymentID(jobID), s.SegmentNo(segment),
		s.ReplacedByIsNil(), s.KindIn("PART_TIME", "SECONDMENT")).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	return row, termLookupError(err)
}

// endTicket 核当前主职门店与请求原店一致，再按目标段反查接收门店资格并写原工作引用。
func (x *workSession) endTicket(t *approvalTicket, seg *ent.HcmPerSegment, in *api.PersonnelAssignmentEndRequest) (*approvalTicket, error) {
	// 原主职门店取自当前主职段，页面对象只能对应它。
	day, err := x.businessToday()
	if err != nil {
		return nil, err
	}
	store, err := x.endStore(seg.EmploymentID, day)
	if err != nil {
		// 发起阶段无有效主职与查无关系同样隐藏，系统错误仍原样返回。
		if errors.Is(err, roles.ErrConflict) {
			return nil, roles.ErrNotFound
		}
		return nil, err
	}
	if t.body.Store != store {
		return nil, roles.ErrNotFound
	}
	// 固定异动原引用按当前主职门店重建，接收门店由服务端反查后核权。
	t.body.entryPayload = x.endPayload(seg, in, day, store)
	if !t.endTargetAllowed(seg) {
		return nil, roles.ErrNotFound
	}
	return t, nil
}

// endSourceAllowed 发起只先核原主职门店动作资格，接收门店稍后由服务端反查。
func (t *approvalTicket) endSourceAllowed() bool {
	if t.me == nil || t.body.Data == nil {
		return false
	}
	q := t.approvalRequest(t.me, "entry", "submit", "DRAFT")
	q.Objects = []string{t.body.Object}
	return t.storePermit(t.me, q, t.body.Store)
}

// endTargetAllowed 目标段接收门店及目录对象由服务端反查，发起人须同时获该店授权。
func (t *approvalTicket) endTargetAllowed(seg *ent.HcmPerSegment) bool {
	t.endSite = t.endSiteOf(seg)
	if t.endSite == nil {
		return false
	}
	q := t.approvalRequest(t.me, "entry", "submit", "DRAFT")
	q.Objects = []string{t.endSite.object}
	return t.storePermit(t.me, q, t.endSite.store)
}

// endTargetSite 审批和执行从目标段重查接收门店，不能沿用页面或旧授权输入。
func (t *approvalTicket) endTargetSite() (*endStoreSite, bool) {
	if t.endSite != nil {
		return t.endSite, true
	}
	if t.row == nil {
		return nil, false
	}
	// 目标段须仍是该工作未替代的当前兼岗或支援段。
	job, err := t.Tx.HcmPerEmployment.Query().Where(j.TenantID(t.row.TenantID), j.EmploymentNo(t.body.Term.Job)).OnlyID(t.ctx)
	if err != nil {
		return t.endSiteFailure(err)
	}
	seg, err := t.Tx.HcmPerSegment.Query().Where(s.TenantID(t.row.TenantID), s.EmploymentID(job), s.SegmentNo(t.body.Term.Segment),
		s.ReplacedByIsNil(), s.KindIn("PART_TIME", "SECONDMENT")).Only(t.ctx)
	if err != nil {
		return t.endSiteFailure(err)
	}
	t.endSite = t.endSiteOf(seg)
	return t.endSite, t.endSite != nil
}

// endSiteFailure 不存在仍按无权隐藏，其他数据库错误留给业务拒绝出口原样返回。
func (t *approvalTicket) endSiteFailure(err error) (*endStoreSite, bool) {
	if !ent.IsNotFound(err) {
		t.endErr = err
	}
	return nil, false
}

// endSiteOf 目标段门店键和目录对象必须唯一对应。
func (x *workSession) endSiteOf(seg *ent.HcmPerSegment) *endStoreSite {
	store := fmt.Sprint(seg.OrgID)
	object := x.storeObject(store)
	if object == "" {
		return nil
	}
	return &endStoreSite{store: store, object: object}
}

// endPayload 生成提前结束固定表单所需的原工作、段和自然止日引用。
func (x *workSession) endPayload(seg *ent.HcmPerSegment, in *api.PersonnelAssignmentEndRequest, day, store string) entryPayload {
	p := &perstore.TermProof{Axis: endAxis(seg.Kind), Day: in.LastDay, Last: in.LastDay, Job: in.EmploymentNo, Segment: in.SegmentNo,
		Store: store, Book: fmt.Sprint(x.Actor.BookID), Service: "PER_ADDITIONAL", Authority: "LOCAL", Submitted: day}
	p.Owner = x.me.Person
	return entryPayload{Owner: x.me.Person, Store: store, Object: in.ObjectId, Key: rand.Text(), Version: in.ExpectedVersion, Term: p,
		Data: &api.PersonnelDraftData{ArrivalDate: &in.LastDay}}
}

// endStore 提前结束按原主职门店授权，派出店与兼岗门店不能借接收权替代。
func (x *workSession) endStore(job int64, day string) (string, error) {
	row, err := x.endPrimary(job, day)
	if err != nil {
		return "", err
	}
	return fmt.Sprint(row.OrgID), nil
}

// endPrimary 锁定业务日当前有效主职段，审批和执行都按同一事实重查。
func (x *workSession) endPrimary(job int64, day string) (*ent.HcmPerSegment, error) {
	today, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, ErrInvalid
	}
	row, err := x.Tx.HcmPerSegment.Query().Where(s.TenantID(int64(x.Actor.TenantID)), s.EmploymentID(job), s.Kind("PRIMARY"),
		s.ReplacedByIsNil(), s.ValidFromLTE(today), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(today))).ForShare().Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrConflict
	}
	return row, err
}

// businessToday 使用账套当地业务日，不换算服务器时区。
func (x *workSession) businessToday() (string, error) {
	loc, err := time.LoadLocation(x.team.Book.TimeZone)
	if err != nil {
		return "", ErrInvalid
	}
	return x.Now.In(loc).Format(time.DateOnly), nil
}

// endPreview 只投影获准的原止日、末日和将退回的实际占用。
func (v *termChange) endPreview() *api.PersonnelAssignmentEndPreview {
	out := &api.PersonnelAssignmentEndPreview{EmploymentNo: v.proof.Job, SegmentNo: v.proof.Segment, Kind: v.segment.Kind,
		OriginalLast: v.end.originalLast, LastDay: v.proof.Day}
	plan := v.previewEndPlan()
	for _, r := range plan.Release {
		out.Releases = append(out.Releases, &api.PersonnelAssignmentEndRelease{QuotaKey: r.Quota, From: r.Period.From, Until: lastDayOf(r.Period.Until)})
	}
	return out
}

// previewEndPlan 复用同一规则按获准生效口径给出将退回的实占。
func (v *termChange) previewEndPlan() per.AdditionalEndPlan {
	if v.end.plan.Action == "APPLY" || v.end.rule.Segment.Segment == "" {
		return v.end.plan
	}
	if plan, err := v.end.rule.Plan(v.proof.Day, "APPROVED", v.end.seats); err == nil && plan.Action == "APPLY" {
		return plan
	}
	return v.end.plan
}

// nextDay 由包含末日得到排他上界。
func nextDay(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, 1).Format(time.DateOnly)
}

// lastDayOf 将规则的排他上界还原为包含末日；空上界保持空。
func lastDayOf(until string) string {
	if until == "" {
		return ""
	}
	day, err := time.Parse(time.DateOnly, until)
	if err != nil {
		return ""
	}
	return day.AddDate(0, 0, -1).Format(time.DateOnly)
}

// endStoreSite 提前结束服务端反查的实际接收门店和对应目录对象。
type endStoreSite struct {
	store  string // 目标段当前任职的门店键
	object string // 目录中该门店唯一对象编号
}

// endFacts 保存本次核实后的计划和建议处置，不写入数据库。
type endFacts struct {
	plan         per.AdditionalEndPlan // 规则层返回的提交、生效或处置建议
	rule         per.AdditionalEnd     // 本次复算的规则输入
	seats        []per.SeatPart        // 当前目标段的实际占用
	originalLast string                // 原自然止日
	naturalUntil string                // 原自然止日的排他上界
	block        string                // 执行受阻类别
}

// readAssignmentEnd 同时服务发起、审批和执行，按当前阶段重算规则。
func (t *approvalTicket) readAssignmentEnd(q perstore.Lookup) (*termChange, error) {
	p := *t.body.Term
	if !endAssignment(p.Axis) || p.Segment == "" {
		return nil, roles.ErrConflict
	}
	// 历史原单缺少提交日时按当前业务日补齐，再判断是否重提。
	today, err := t.businessToday()
	if err != nil {
		return nil, err
	}
	if p.Submitted == "" {
		p.Submitted = today
	}
	// 只有前序正式提交过的新稿才保留首次提交日。
	again, err := t.endDraftResubmit()
	if err != nil {
		return nil, err
	}
	v := &termChange{approvalTicket: t, q: q, proof: p, endResubmit: again}
	return v.reviewEnd(today)
}

// endDraftResubmit 只按前序修订的正式受理记录判断重提，不看理由文字或当前日。
func (t *approvalTicket) endDraftResubmit() (bool, error) {
	if t.row == nil || t.row.PreviousID == nil || t.row.ApprovalState != "DRAFT" {
		return false, nil
	}
	prev, err := t.Tx.HcmRevision.Get(t.ctx, *t.row.PreviousID)
	if ent.IsNotFound(err) {
		return false, roles.ErrConflict
	}
	if err != nil {
		return false, err
	}
	return prev.SubmittedAt != nil, nil
}

// reviewEnd 工作、目标段、自然止日和派出事实必须同时成立。
func (v *termChange) reviewEnd(today string) (*termChange, error) {
	job, segment, err := v.endRows()
	if err != nil {
		return nil, err
	}
	// 先核当前主职门店、核算主账、自然止日和边界，再冻结身份并重算当前阶段。
	natural, err := v.reviewBound(job, segment, today)
	if err != nil {
		return nil, err
	}
	if err = v.bindEnd(job, segment); err != nil {
		return nil, err
	}
	if err = v.draftEnd(); err != nil {
		return nil, err
	}
	// 提交、审批与执行都按同一规则输入重新计算。
	if err = v.planEnd(today, natural); err != nil {
		return nil, err
	}
	return v, nil
}

// reviewBound 审批和执行先重查当前主职与主账，再核自然止日和提前结束边界。
func (v *termChange) reviewBound(job *ent.HcmPerEmployment, segment *ent.HcmPerSegment, today string) (string, error) {
	if err := v.endOriginal(job, today); err != nil {
		return "", err
	}
	return v.resolveNatural(job, segment)
}

// endOriginal 当前主职门店或主账已变化即拒绝，同时核所选末日与当天的主账覆盖。
func (v *termChange) endOriginal(job *ent.HcmPerEmployment, today string) error {
	primary, err := v.endPrimary(job.ID, today)
	if err != nil {
		return err
	}
	if fmt.Sprint(primary.OrgID) != v.proof.Store {
		return roles.ErrForbidden
	}
	check := *v
	check.segment = primary
	// 先保留普通异动的所选末日覆盖口径。
	if err = check.authority(); err != nil {
		return err
	}
	if check.proof.Day == today {
		return nil
	}
	// 迟办还须核对办理当天的当前主账，其他异动不进入此分支。
	check.proof.Day = today
	return check.authority()
}

// resolveNatural 按当前段和工作止日核验原自然止日及提前结束边界。
func (v *termChange) resolveNatural(job *ent.HcmPerEmployment, segment *ent.HcmPerSegment) (string, error) {
	natural, err := endNatural(job, segment)
	if err != nil {
		return "", err
	}
	p, stage := &v.proof, v.endStage()
	// 已生效后段的自然止日已经改写，冻结的原止日以申请内容为准。
	if stage == "APPLIED" && p.NaturalLast != "" {
		natural = nextDay(p.NaturalLast)
	}
	if p.NaturalLast == "" {
		p.NaturalLast = lastDayOf(natural)
	}
	if !v.matchEnd(natural, stage) {
		return "", roles.ErrConflict
	}
	return natural, nil
}

// bindEnd 冻结原段身份并核对本人和正式人员键。
func (v *termChange) bindEnd(job *ent.HcmPerEmployment, segment *ent.HcmPerSegment) error {
	p := &v.proof
	p.Last = p.Day
	v.job, v.segment = job, segment
	v.digest = orgDigest(v.subject, job.ID, job.EmploymentNo, job.EmployerKey, segment.ID, segment.SegmentNo, segment.Kind,
		p.Axis, p.Day, p.Submitted, p.NaturalLast)
	return v.moveSubject()
}

// draftEnd 新建时由服务端回填自然止日，之后的修订必须沿用同一依据。
func (v *termChange) draftEnd() error {
	if v.row != nil {
		return nil
	}
	v.body.Term = &v.proof
	if !v.permit(v.me, "entry", "submit", "DRAFT") {
		return roles.ErrForbidden
	}
	return nil
}

// endRows 锁定工作与指定段，不允许以别的任职接续本次结束。
func (v *termChange) endRows() (*ent.HcmPerEmployment, *ent.HcmPerSegment, error) {
	p, q := v.proof, v.q
	// 先锁定生效日仍有效的原工作并核对版本和原账套。
	job, err := v.Tx.HcmPerEmployment.Query().Where(j.TenantID(q.Tenant), j.EmploymentNo(p.Job),
		j.ValidFromLTE(q.Day), j.Or(j.ValidUntilIsNil(), j.ValidUntilGT(q.Day))).ForShare().Only(v.ctx)
	if err != nil {
		return nil, nil, termLookupError(err)
	}
	if p.Company != "" && p.Company != job.EmployerKey || job.Version != q.Version || job.ExitRef != nil || job.OriginBookID != q.Book {
		return nil, nil, roles.ErrConflict
	}
	v.proof.Company = job.EmployerKey
	// 目标段必须属于本次工作和指定任职类型。
	segment, err := v.Tx.HcmPerSegment.Query().Where(s.TenantID(q.Tenant), s.EmploymentID(job.ID), s.SegmentNo(p.Segment),
		s.ReplacedByIsNil(), s.KindIn("PART_TIME", "SECONDMENT")).ForShare().Only(v.ctx)
	if err != nil {
		return nil, nil, termLookupError(err)
	}
	if segment.ValidFrom.Format(time.DateOnly) > p.Day {
		return nil, nil, roles.ErrConflict
	}
	return job, segment, nil
}

// endNatural 兼岗没有独立止日时以工作止日为自然止日。
func endNatural(job *ent.HcmPerEmployment, segment *ent.HcmPerSegment) (string, error) {
	until := segment.ValidUntil
	if until == nil {
		until = job.ValidUntil
	}
	if until == nil {
		return "", nil
	}
	return until.Format(time.DateOnly), nil
}

// matchEnd 冻结的原止日必须仍与当前段一致；末日必须严格早于原止日。
func (v *termChange) matchEnd(natural, stage string) bool {
	p := v.proof
	if p.Day == "" || p.Submitted == "" || p.Day < p.Submitted {
		return false
	}
	if natural == "" || stage == "APPLIED" {
		return true
	}
	// 原止日当天结束等同未改变，提前结束必须严格更早。
	return p.NaturalLast == lastDayOf(natural) && p.Day < lastDayOf(natural)
}

// planEnd 按阶段重算规则；执行阶段的新派出、锁期和自然到期转受阻。
func (v *termChange) planEnd(today, natural string) error {
	dispatches, locks, err := v.endEvidence(natural)
	if err != nil {
		return err
	}
	v.end = &endFacts{originalLast: lastDayOf(natural), naturalUntil: natural}
	if natural != "" && v.end.originalLast < v.proof.Day {
		return roles.ErrConflict
	}
	seats, err := v.endSeats()
	if err != nil {
		return err
	}
	// 一次性把派出、锁期和实占交给规则层，提交与执行共用同一结果。
	q := v.endRule(dispatches, locks)
	v.end.rule, v.end.seats = q, seats
	return v.resolveEnd(q, today, v.endStage(), seats)
}

// endEvidence 锁内读取派出支援与锁期，漏装或无效按冲突处理。
func (v *termChange) endEvidence(natural string) ([]per.Matter, []orgfacts.Period, error) {
	p := v.proof
	period := orgfacts.Period{From: p.Day, Until: natural}
	dispatches, err := perstore.EndDispatches(v.ctx, v.Tx, perstore.EndDispatchQuery{Tenant: v.q.Tenant, PersonID: v.job.PersonID,
		Subject: v.subject, Company: p.Company, Segment: p.Segment, ParentID: v.segment.ID, Period: period})
	if err != nil {
		return nil, nil, err
	}
	locks, err := v.endLocks(period)
	return dispatches, locks, err
}

// endRule 组装规则层唯一输入，全部业务判定仍由 per.AdditionalEnd 完成。
func (v *termChange) endRule(dispatches []per.Matter, locks []orgfacts.Period) per.AdditionalEnd {
	p := v.proof
	return per.AdditionalEnd{DispatchComplete: true, LockedComplete: true, Dispatch: dispatches, Segment: formalAssignment(v.segment, v.job, v.subject),
		Work: rosterSpan(v.job.ValidFrom, v.job.ValidUntil), Submitted: p.Submitted, LastDay: p.Day, Locked: locks}
}

// resolveEnd 提交、审批和执行采用同一规则结果，执行阶段冲突只转受阻。
func (v *termChange) resolveEnd(q per.AdditionalEnd, today, stage string, seats []per.SeatPart) error {
	plan, err := q.Plan(today, stage, seats)
	if err != nil {
		if stage != "APPROVED" || !errors.Is(err, orgfacts.ErrConflict) {
			return conflictOf(err)
		}
		return v.blockedEnd(q, today, seats)
	}
	v.end.plan = plan
	if plan.Action == "VERIFY_TERMINATION" {
		v.end.block = "PER_BASIS_INVALID"
	}
	return nil
}

// blockedEnd 执行受阻只记录原因，不提前退额也不改写原自然止日。
func (v *termChange) blockedEnd(q per.AdditionalEnd, today string, seats []per.SeatPart) error {
	cause, err := endBlockCause(q, today, "APPROVED", seats)
	if err != nil {
		return err
	}
	v.end.block = cause
	return nil
}

// endBlockCause 只按规则层对同一输入的结果区分派出依赖与锁期，不另写判定。
func endBlockCause(q per.AdditionalEnd, today, stage string, seats []per.SeatPart) (string, error) {
	noLock := q
	noLock.Locked = nil
	// 去掉锁期后仍冲突，说明规则层判定的是派出依赖。
	if _, err := noLock.Plan(today, stage, seats); err != nil {
		if !errors.Is(err, orgfacts.ErrConflict) {
			return "", conflictOf(err)
		}
		none := noLock
		none.Dispatch = nil
		if _, e := none.Plan(today, stage, seats); e != nil {
			return "", conflictOf(err)
		}
		return "PER_DEPENDENCY", nil
	}
	// 锁期单独生效时归执行锁期受阻。
	noDispatch := q
	noDispatch.Dispatch = nil
	if _, err := noDispatch.Plan(today, stage, seats); err == nil {
		return "", roles.ErrConflict
	}
	return "PER_PERIOD_LOCK", nil
}

// endLocks 按原单公司读取本次核对期间的已启用锁。
func (v *termChange) endLocks(period orgfacts.Period) ([]orgfacts.Period, error) {
	from, err := time.Parse(time.DateOnly, period.From)
	if err != nil {
		return nil, roles.ErrConflict
	}
	w := perstore.ExecutionPeriods{Business: "MOVE", Companies: v.endLockCompanies(), From: from, Aliases: v.aliases}
	if err := endLockUntil(&w, period.Until); err != nil {
		return nil, err
	}
	// 锁期读取沿用执行期同一份双人核准核验。
	d := &ent.HcmPerDocket{TenantID: v.q.Tenant, BookID: v.q.Book}
	r := perstore.ExecutionRecord{Docket: d, At: v.Now, Row: &ent.HcmExecution{HandlerCode: "PER_TERM"}}
	if err = r.Periods(v.ctx, v.Tx, &w); err != nil {
		return nil, err
	}
	return endLockSpans(w.Locks), nil
}

// endLockCompanies 锁期按原主职与目标工作实际两侧公司去重；当前创建约束两侧同公司。
func (v *termChange) endLockCompanies() []string {
	out := []string{}
	if v.proof.Company != "" {
		out = append(out, v.proof.Company)
	}
	// 目标侧同属原工作，当前跨公司不可达，仍按实际雇主补入并去重。
	if v.job != nil && v.job.EmployerKey != "" && v.job.EmployerKey != v.proof.Company {
		out = append(out, v.job.EmployerKey)
	}
	return out
}

// endLockUntil 将包含末日转换为执行期排他上界。
func endLockUntil(w *perstore.ExecutionPeriods, day string) error {
	if day == "" {
		return nil
	}
	until, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return roles.ErrConflict
	}
	w.Until = &until
	return nil
}

// endLockSpans 只投影规则层需要的锁定起止期间。
func endLockSpans(rows []*ent.HcmPerPeriodLock) []orgfacts.Period {
	out := make([]orgfacts.Period, 0, len(rows))
	for _, row := range rows {
		out = append(out, rosterSpan(row.ValidFrom, row.ValidUntil))
	}
	return out
}

// endSeats 只取目标段尚未替代的实占，已释放片不重复计算。
func (v *termChange) endSeats() ([]per.SeatPart, error) {
	rows, err := v.Tx.HcmPerSeat.Query().Where(u.TenantID(v.q.Tenant), u.SegmentID(v.segment.ID), u.State("USED"),
		u.SupersededByIsNil()).ForShare().All(v.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]per.SeatPart, 0, len(rows))
	for _, r := range rows {
		out = append(out, per.SeatPart{Job: v.segment.SegmentNo, Quota: r.QuotaKey, Unit: r.SliceNo, Period: rosterSpan(r.ValidFrom, r.ValidUntil)})
	}
	return out, nil
}

// endStage 发起、审批、未知和执行分别使用规则层固定阶段。
func (v *termChange) endStage() string {
	// 已生成执行事实后按执行状态固定阶段。
	if v.execution != nil {
		if v.execution.State == "APPLIED" {
			return "APPLIED"
		}
		return "APPROVED"
	}
	// 受理后的审批阶段直接沿用冻结进度。
	switch v.Value.State {
	case "PENDING":
		return "PENDING"
	case "APPROVED":
		return "APPROVED"
	}
	// 退回或撤回新稿已正式提交过，重提按待审阶段而非首提日约束。
	if v.endResubmit {
		return "PENDING"
	}
	return "SUBMIT"
}

// conflictOf 规则层缺失依据按冲突返回，参数错误仍为无效。
func conflictOf(err error) error {
	if errors.Is(err, orgfacts.ErrInvalid) {
		return roles.ErrInvalid
	}
	return roles.ErrConflict
}

// endOverdueReason 越过原自然止日的提前结束统一使用同一退回理由。
const endOverdueReason = "已越过原自然止日，提前结束申请退回"

// forcedReturn 越过自然止日的提前结束在审批前转为正式退回，保留同一请求摘要。
func (t *approvalTicket) forcedReturn(q *api.PersonnelApprovalAction) error {
	// 只按原单当前规则结果判断自然止日是否已过，不比较任何退回理由文字。
	if q.Action != "APPROVE" || !t.returnEnd() {
		return nil
	}
	q.Action, q.Reason = "RETURN", endOverdueReason
	return nil
}

// returnEnd 审批时原自然止日已过，只能退回而不能继续批准。
func (t *approvalTicket) returnEnd() bool {
	if t.body.Term == nil || !endAssignment(t.body.Term.Axis) {
		return false
	}
	v, err := t.loadTerm()
	return err == nil && v.end != nil && v.end.plan.Action == "RETURN"
}
