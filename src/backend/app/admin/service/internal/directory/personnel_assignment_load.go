// 兼岗与支援从锁内工作和核准目录重建依据，审批、执行不替换原申请。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// readAssignment 复制选择后复核，不用新查到的资料覆盖原单。
func (t *approvalTicket) readAssignment(q perstore.Lookup) (*termChange, error) {
	p := *t.body.Term
	if !additionalAssignment(p.Axis) || p.Service != "PER_ADDITIONAL" || p.Target == nil || p.Company != p.Target.Company {
		return nil, roles.ErrConflict
	}
	d := *p.Target
	p.Target = &d
	v := &termChange{approvalTicket: t, q: q, proof: p}
	return v.reviewAssignment()
}

// reviewAssignment 工作版本、本人、门店和派出依据均按当前锁内原件判断。
func (v *termChange) reviewAssignment() (*termChange, error) {
	if err := v.reviewOriginal(); err != nil {
		return nil, err
	}
	if v.job.Version != v.q.Version || v.job.ExitRef != nil || v.job.OriginBookID != v.q.Book {
		return nil, roles.ErrConflict
	}
	// 新建与在办复验采用同一份工作和派出段。
	if err := v.moveSubject(); err != nil {
		return nil, err
	}
	if err := v.resolveAssignment(); err != nil {
		return nil, err
	}
	if err := v.reviewAdditional(); err != nil {
		return nil, err
	}
	if v.row != nil {
		return v, v.checkMoveDocket()
	}
	return v, nil
}

// resolveAssignment 兼岗自有份额，支援只沿用派出段的份额、数量和占用证明。
func (v *termChange) resolveAssignment() error {
	p := &v.proof
	if p.Axis == "SECONDMENT" {
		p.ParentOccupancy, p.Share, p.Amount = v.segment.OccupancyKey, v.segment.ShareKey, v.segment.Fte
	}
	post, err := v.q.TransferPost(v.ctx, v.Tx.Client(), p.Target)
	if err != nil {
		return err
	}
	end, err := additionalEnd(*p)
	if err != nil || fmt.Sprint(post.DepartmentID) != v.body.AssignmentDept || !coversAssignment(post.ValidUntil, end) {
		return roles.ErrConflict
	}
	// 不把岗位地点和名额交给经办人补填。
	v.post = post
	p.Target.Quota, p.Target.Worksite = post.QuotaKey, post.LocationKey
	v.digest = orgDigest(v.subject, v.job, v.segment, post)
	if err = v.assignmentRelation(end); err != nil {
		return err
	}
	return v.assignmentDuty(end)
}

// coversAssignment 有限版不能证明无限期间。
func coversAssignment(until *time.Time, end time.Time) bool {
	return until == nil || !end.IsZero() && !until.Before(end)
}

// assignmentDuty 保留正规责任版本及本单派出和接收选择，不能把门店间的工资责任混用。
func (v *termChange) assignmentDuty(end time.Time) error {
	d, q := v.proof.Target, v.q
	q.Store = d.Store
	f, err := q.Duty(v.ctx, v.Tx.Client(), perstore.DutyRequest{Company: d.Company, Group: d.PayGroup})
	if err != nil {
		return err
	}
	if f.Worksite != d.Worksite || !coversAssignment(f.Duty.ValidUntil, end) || !coversAssignment(f.Payroll.ValidUntil, end) {
		return roles.ErrConflict
	}
	entry := f.EntryProof
	entry.Status, entry.Segment, entry.Position, entry.Quota, entry.Relation = "", d.Segment, d.Position, d.Quota, d.Relation
	d.EntryProof = entry
	// 资料版本变化需重新送审，不能只比对显示名称。
	v.digest = orgDigest(v.digest, v.proof, f.Duty.ID, f.Duty.Digest, f.Payroll.ID, f.Payroll.Digest)
	v.source, err = f.TransferBasis(v.proof)
	return err
}

// assignmentRelation 补办兼岗时按各日生效类型核实免占，缺一段也不猜测。
func (v *termChange) assignmentRelation(end time.Time) error {
	q := v.Tx.HcmPerTerm.Query().Where(h.TenantID(v.q.Tenant), h.EmploymentID(v.job.ID), h.Axis("RELATION"), h.ReplacedByIsNil(), h.Or(h.ValidUntilIsNil(), h.ValidUntilGT(v.q.Day)))
	if !end.IsZero() {
		q.Where(h.ValidFromLT(end))
	}
	rows, err := q.Order(ent.Asc(h.FieldValidFrom)).ForShare().All(v.ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 || rows[0].ValidFrom.After(v.q.Day) {
		return roles.ErrConflict
	}
	// 兼岗跨期逐片核对，派出凭证须在同一用工期内。
	v.proof.Target.Relation = rows[0].ValueKey
	v.digest = orgDigest(v.digest, rows)
	if v.proof.Axis == "PART_TIME" {
		return v.partPeriods(rows)
	}
	if len(rows) != 1 || !per.IsKnownRelation(rows[0].ValueKey) || !coversAssignment(rows[0].ValidUntil, end) {
		return roles.ErrConflict
	}
	return nil
}

// partPeriods 复用用工类型交集算法。只有全段均为劳务才能整段申请免占。
func (v *termChange) partPeriods(rows []*ent.HcmPerTerm) error {
	d := v.proof.Target
	span, err := per.BusinessPeriod(v.proof.Day, v.proof.Last)
	if err != nil {
		return roles.ErrConflict
	}
	job := per.SeatNeed{Kind: "PART_TIME", Job: d.Segment, Quota: d.Quota, Period: span, FTE: v.proof.Amount, Exempt: d.SeatExempt}
	if err = v.partReason(&job); err != nil {
		return err
	}
	// 既有类型变化不能因兼岗起日更早而被忽略。
	var terms []per.RelationWindow
	for _, r := range rows {
		terms = append(terms, per.RelationWindow{Period: rosterSpan(r.ValidFrom, r.ValidUntil), Kind: r.ValueKey})
	}
	if _, err = per.PartTimeSeats(job, terms, nil); err != nil {
		return roles.ErrConflict
	}
	return nil
}

// partReason 免占须验证原密封说明仍属于本工作本人。
func (v *termChange) partReason(job *per.SeatNeed) error {
	if !job.Exempt {
		return nil
	}
	ref := v.proof.Target.ExemptRef
	if ref == nil {
		return roles.ErrConflict
	}
	job.Reason = fmt.Sprint(*ref)
	reasons, err := perstore.ExemptionReasons(v.ctx, v.Tx, v.job, []int64{*ref})
	if err != nil {
		return err
	}
	v.digest = orgDigest(v.digest, reasons)
	return nil
}

// assignmentSeat 正式申请不接收预置名额单位，实际选择交给整单预留。
func (v *termChange) assignmentSeat() (perstore.SeatProof, error) {
	if v.body.AssignmentDept == "" {
		return v.q.AdditionalSeat(v.ctx, v.Tx.Client(), v.proof)
	}
	p, d := v.proof, v.proof.Target
	hold := p.Axis == "PART_TIME" && !d.SeatExempt
	return perstore.SeatProof{Book: p.Book, Company: d.Company, Store: d.Store, Source: v.q.Key, Version: v.body.Version, Segment: d.Segment,
		Arrival: p.Day, Quota: d.Quota, Share: p.Share, Amount: p.Amount, Reserve: &hold}, nil
}
