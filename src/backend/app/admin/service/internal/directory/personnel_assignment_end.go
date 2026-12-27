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
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), true, func(x *workSession) error {
		seg, err := x.endSegment(in.EmploymentNo, in.SegmentNo)
		if err != nil {
			return err
		}
		t, err := x.endTicket(seg, in)
		if err != nil {
			return err
		}
		// 锁内完成幂等判断与原单登记。
		out, err = t.requestMove(in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PreviewAssignmentEnd 只读核对原止日、所选末日及将退回的占用。
func (w Workflow) PreviewAssignmentEnd(ctx context.Context, in *api.PersonnelAssignmentEndRequest) (*api.PersonnelAssignmentEndPreview, error) {
	if !validEnd(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelAssignmentEndPreview
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), false, func(x *workSession) error {
		seg, err := x.endSegment(in.EmploymentNo, in.SegmentNo)
		if err != nil {
			return err
		}
		t, err := x.endTicket(seg, in)
		if err != nil {
			return err
		}
		v, err := t.loadTerm()
		if err != nil {
			return err
		}
		out = v.endPreview()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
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

// endTicket 先核本店资格，再写入固定异动表单所需的原工作引用。
func (x *workSession) endTicket(seg *ent.HcmPerSegment, in *api.PersonnelAssignmentEndRequest) (*approvalTicket, error) {
	object := in.ObjectId
	store := x.entryStore(object)
	if x.me == nil || store == "" || store != fmt.Sprint(seg.OrgID) {
		return nil, ErrForbidden
	}
	day, err := x.businessToday()
	if err != nil {
		return nil, err
	}
	p := &perstore.TermProof{Axis: endAxis(seg.Kind), Day: in.LastDay, Last: in.LastDay, Job: in.EmploymentNo, Segment: in.SegmentNo,
		Store: store, Book: fmt.Sprint(x.Actor.BookID), Service: "PER_ADDITIONAL", Authority: "LOCAL", Submitted: day}
	p.Owner = x.me.Person
	t := &approvalTicket{ticket: &ticket{workSession: x}}
	t.body.entryPayload = entryPayload{Owner: x.me.Person, Store: store, Object: object, Key: rand.Text(), Version: in.ExpectedVersion, Term: p,
		Data: &api.PersonnelDraftData{ArrivalDate: &in.LastDay}}
	if !t.moveOriginAllowed() {
		return nil, ErrForbidden
	}
	return t, nil
}

// businessToday 使用账套当地业务日，不换算服务器时区。
func (x *workSession) businessToday() (string, error) {
	loc, err := time.LoadLocation(x.team.Book.TimeZone)
	if err != nil {
		return "", ErrInvalid
	}
	return x.Now.In(loc).Format(time.DateOnly), nil
}

// endPreview 只投影获准的原止日、末日和退额日期。
func (v *termChange) endPreview() *api.PersonnelAssignmentEndPreview {
	out := &api.PersonnelAssignmentEndPreview{EmploymentNo: v.proof.Job, SegmentNo: v.proof.Segment, Kind: v.segment.Kind,
		OriginalLast: v.end.originalLast, LastDay: v.proof.Day}
	for _, r := range v.end.plan.Release {
		out.Releases = append(out.Releases, &api.PersonnelAssignmentEndRelease{QuotaKey: r.Quota, From: r.Period.From, Until: lastDayOf(r.Period.Until)})
	}
	return out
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

// endFacts 保存本次核实后的计划和建议处置，不写入数据库。
type endFacts struct {
	plan         per.AdditionalEndPlan // 规则层返回的提交、生效或处置建议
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
	today, err := t.businessToday()
	if err != nil {
		return nil, err
	}
	if p.Submitted == "" {
		p.Submitted = today
	}
	v := &termChange{approvalTicket: t, q: q, proof: p}
	return v.reviewEnd(today)
}

// reviewEnd 工作、目标段、自然止日和派出事实必须同时成立。
func (v *termChange) reviewEnd(today string) (*termChange, error) {
	job, segment, err := v.endRows()
	if err != nil {
		return nil, err
	}
	natural, err := endNatural(job, segment)
	if err != nil {
		return nil, err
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
		return nil, roles.ErrConflict
	}
	p.Last = p.Day
	v.job, v.segment = job, segment
	v.digest = orgDigest(v.subject, job.ID, job.EmploymentNo, job.EmployerKey, segment.ID, segment.SegmentNo, segment.Kind,
		p.Axis, p.Day, p.Submitted, p.NaturalLast)
	if err = v.moveSubject(); err != nil {
		return nil, err
	}
	// 新建时由服务端回填自然止日，之后的修订必须沿用同一依据。
	if v.row == nil {
		v.body.Term = p
		if !v.permit(v.me, "entry", "submit", "DRAFT") {
			return nil, roles.ErrForbidden
		}
	}
	if err = v.planEnd(today, natural); err != nil {
		return nil, err
	}
	return v, nil
}

// endRows 锁定工作与指定段，不允许以别的任职接续本次结束。
func (v *termChange) endRows() (*ent.HcmPerEmployment, *ent.HcmPerSegment, error) {
	p, q := v.proof, v.q
	job, err := v.Tx.HcmPerEmployment.Query().Where(j.TenantID(q.Tenant), j.EmploymentNo(p.Job),
		j.ValidFromLTE(q.Day), j.Or(j.ValidUntilIsNil(), j.ValidUntilGT(q.Day))).ForShare().Only(v.ctx)
	if err != nil {
		return nil, nil, termLookupError(err)
	}
	if p.Company != "" && p.Company != job.EmployerKey || job.Version != q.Version || job.ExitRef != nil || job.OriginBookID != q.Book {
		return nil, nil, roles.ErrConflict
	}
	v.proof.Company = job.EmployerKey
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
	p := &v.proof
	dispatches, err := perstore.EndDispatches(v.ctx, v.Tx, perstore.EndDispatchQuery{Tenant: v.q.Tenant, PersonID: v.job.PersonID,
		Subject: v.subject, Company: p.Company, Segment: p.Segment, Period: orgfacts.Period{From: p.Day, Until: natural}})
	if err != nil {
		return err
	}
	locks, err := v.endLocks(orgfacts.Period{From: p.Day, Until: natural})
	if err != nil {
		return err
	}
	v.end = &endFacts{originalLast: lastDayOf(natural), naturalUntil: natural}
	if natural != "" && v.end.originalLast < p.Day {
		return roles.ErrConflict
	}
	stage := v.endStage()
	// 派出或锁期已不允许继续办理时保留原段，只记录可供独立处置的依据。
	if v.endBlocked(dispatches, locks, stage) {
		dispatches, locks = nil, nil
	}
	seats, err := v.endSeats()
	if err != nil {
		return err
	}
	plan, err := per.AdditionalEnd{DispatchComplete: true, LockedComplete: true, Dispatch: dispatches, Segment: formalAssignment(v.segment, v.job, v.subject),
		Work: rosterSpan(v.job.ValidFrom, v.job.ValidUntil), Submitted: p.Submitted, LastDay: p.Day, Locked: locks}.Plan(today, stage, seats)
	if err != nil {
		return conflictOf(err)
	}
	v.end.plan = plan
	if plan.Action == "VERIFY_TERMINATION" {
		v.end.block = "PER_BASIS_INVALID"
	}
	return nil
}

// endBlocked 执行阶段的派出或锁期冲突不提前退额，只转受阻。
func (v *termChange) endBlocked(dispatches []per.Matter, locks []orgfacts.Period, stage string) bool {
	if stage != "APPROVED" {
		return false
	}
	if v.dispatchBlocked(dispatches, v.proof.Day) {
		v.end.block = "PER_DEPENDENCY"
		return true
	}
	if windowLocked(orgfacts.Period{From: v.proof.Day, Until: v.end.naturalUntil}, locks) {
		v.end.block = "PER_PERIOD_LOCK"
		return true
	}
	return false
}

// dispatchBlocked 兼岗仍有未结束的派出支援时不能提前结束。
func (v *termChange) dispatchBlocked(rows []per.Matter, today string) bool {
	if v.segment.Kind != "PART_TIME" {
		return false
	}
	for _, r := range rows {
		if r.Kind != "SUPPORT" || r.ParentSegment != v.proof.Segment {
			continue
		}
		if r.Stage != "EFFECTIVE" || r.Period.Until == "" || r.Period.Until > today {
			return true
		}
	}
	return false
}

// windowLocked 剩余期间与已启用锁期有交集即须转执行受阻。
func windowLocked(p orgfacts.Period, rows []orgfacts.Period) bool {
	for _, r := range rows {
		if (p.Until == "" || r.From < p.Until) && (r.Until == "" || p.From < r.Until) {
			return true
		}
	}
	return false
}

// endLocks 按原单公司读取本次核对期间的已启用锁。
func (v *termChange) endLocks(period orgfacts.Period) ([]orgfacts.Period, error) {
	to, err := time.Parse(time.DateOnly, period.From)
	if err != nil {
		return nil, roles.ErrConflict
	}
	w := perstore.ExecutionPeriods{Business: "MOVE", Companies: []string{v.proof.Company}, From: to, Aliases: v.aliases}
	if period.Until != "" {
		until, e := time.Parse(time.DateOnly, period.Until)
		if e != nil {
			return nil, roles.ErrConflict
		}
		w.Until = &until
	}
	d := &ent.HcmPerDocket{TenantID: v.q.Tenant, BookID: v.q.Book}
	r := perstore.ExecutionRecord{Docket: d, At: v.Now, Row: &ent.HcmExecution{HandlerCode: "PER_TERM"}}
	if err = r.Periods(v.ctx, v.Tx, &w); err != nil {
		return nil, err
	}
	out := make([]orgfacts.Period, 0, len(w.Locks))
	for _, l := range w.Locks {
		out = append(out, rosterSpan(l.ValidFrom, l.ValidUntil))
	}
	return out, nil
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
	if v.execution != nil {
		if v.execution.State == "APPLIED" {
			return "APPLIED"
		}
		return "APPROVED"
	}
	switch v.Value.State {
	case "PENDING":
		return "PENDING"
	case "APPROVED":
		return "APPROVED"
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

// returnEnd 审批时原自然止日已过，只能退回而不能继续批准。
func (t *approvalTicket) returnEnd() bool {
	if t.body.Term == nil || !endAssignment(t.body.Term.Axis) {
		return false
	}
	v, err := t.loadTerm()
	return err == nil && v.end != nil && v.end.plan.Action == "RETURN"
}
