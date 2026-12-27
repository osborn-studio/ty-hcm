// 额外任职按实际期间核对原雇佣、父段和接收店，不能依赖查看人能否读取原职。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"time"
	// 份额和期间规则复用原组织口径。
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// additionalTarget 先核对整段雇佣期，再读取派出原段。
func (v *termChange) additionalTarget() error {
	p, q := v.proof, v.q
	end, err := additionalEnd(p)
	if err != nil {
		return err
	}
	// 实际雇佣必须持续到本次支援的末日。
	v.job, err = v.Tx.HcmPerEmployment.Query().Where(j.TenantID(q.Tenant), j.EmploymentNo(p.Job), j.EmployerKey(p.Company),
		j.ValidFromLTE(q.Day), j.Or(j.ValidUntilIsNil(), j.ValidUntilGTE(end))).ForShare().Only(v.ctx)
	if err != nil {
		return termLookupError(err)
	}
	if v.body.AssignmentDept == "" && v.job.RelationKind != p.Target.Relation || v.entryStore(p.Target.Object) != p.Target.Store {
		return roles.ErrConflict
	}
	return v.authorizeAdditional(end)
}

// authorizeAdditional 原授权也必须同时覆盖接收店。
func (v *termChange) authorizeAdditional(end time.Time) error {
	// 兼岗无明示末日时，以工作排他止日为上限。
	if end.IsZero() && v.job.ValidUntil != nil {
		end = *v.job.ValidUntil
		if !v.q.Day.Before(end) {
			return roles.ErrConflict
		}
		v.proof.Last = end.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if v.row == nil {
		v.body.Term = &v.proof
		if !v.permit(v.me, "entry", "submit", "DRAFT") {
			return roles.ErrForbidden
		}
	}
	return v.originalAssignment(end)
}

// additionalEnd 业务末日只在这里转换为排他上界。
func additionalEnd(p perstore.TermProof) (time.Time, error) {
	span, err := per.BusinessPeriod(p.Day, p.Last)
	if err != nil {
		return time.Time{}, roles.ErrConflict
	}
	if p.Axis == "PART_TIME" && span.Until == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.DateOnly, span.Until)
}

// originalAssignment 兼职核对在职关系，支援要求单一派出段完整覆盖本次申请。
func (v *termChange) originalAssignment(end time.Time) error {
	p, q := v.proof, v.q
	query := v.Tx.HcmPerSegment.Query().Where(s.TenantID(q.Tenant), s.EmploymentID(v.job.ID), s.ValidFromLTE(q.Day), s.ReplacedByIsNil())
	if p.Axis == "SECONDMENT" {
		query.Where(s.SegmentNo(p.ParentSegment), s.Or(s.ValidUntilIsNil(), s.ValidUntilGTE(end)))
	} else {
		query.Where(s.Kind("PRIMARY"), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(q.Day)))
	}
	return v.chooseOriginal(query)
}

// chooseOriginal 只接受一条完整覆盖的派出依据。
func (v *termChange) chooseOriginal(query *ent.HcmPerSegmentQuery) error {
	p := v.proof
	row, err := query.ForShare().Only(v.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	// 不以接收权推断原店资格。
	if fmt.Sprint(row.OrgID) != p.Store {
		return roles.ErrForbidden
	}
	v.segment = row
	return v.authority()
}

// reviewAdditional 独立校验接收凭证和原额，保留现有主职。
func (v *termChange) reviewAdditional() error {
	x := &transferChange{termChange: v}
	v.transfer = x
	seat, err := v.assignmentSeat()
	if err != nil {
		return err
	}
	v.seat = seat
	return x.verifyAdditionalShare()
}

// verifyAdditionalShare 送审前后都复核原额及接收单位。
func (x *transferChange) verifyAdditionalShare() error {
	v := x.termChange
	end, err := additionalEnd(v.proof)
	if err != nil {
		return err
	}
	if err = x.availableShare(end); err != nil {
		return err
	}
	// 预占在送审后才出现，不能加入初次受理摘要。
	v.digest = orgDigest(v.digest, v.seat, x.originalEvidence())
	if v.row == nil {
		return nil
	}
	return x.reviewDestination(end)
}

// availableShare 已有支援不能重叠，独立兼职不可借用现有份额。
func (x *transferChange) availableShare(end time.Time) error {
	p, q := x.proof, x.q
	overlap := x.Tx.HcmPerSegment.Query().Where(s.TenantID(q.Tenant), s.EmploymentID(x.job.ID), s.ReplacedByIsNil(),
		s.ShareKey(p.Share), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(q.Day)))
	if !end.IsZero() {
		overlap.Where(s.ValidFromLT(end))
	}
	if p.Axis == "SECONDMENT" {
		overlap.Where(s.Kind("SECONDMENT"))
	}
	// 已存在的原额兼职也属于冲突。
	busy, err := overlap.Exist(x.ctx)
	if err != nil {
		return err
	}
	if busy {
		return roles.ErrConflict
	}
	if p.Axis == "PART_TIME" {
		return nil
	}
	return x.parentSeat(end)
}

// parentSeat 已历史释放的原额只可覆盖原先实际有效的日期。
func (x *transferChange) parentSeat(end time.Time) error {
	p, q := x.proof, x.q
	rows, err := x.Tx.HcmPerSeat.Query().Where(perstore.SeatPeriod, u.TenantID(q.Tenant), u.SegmentID(x.segment.ID), u.SupersededByIsNil()).
		Order(ent.Asc(u.FieldValidFrom, u.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if x.segment.OccupancyKey != p.ParentOccupancy || x.segment.ShareKey != p.Share {
		return roles.ErrConflict
	}
	if err = x.parentCoverage(rows, end); err != nil {
		return err
	}
	// 业务核准的接收证据明确回指这一组原额。
	x.original = rows
	child, parent := x.assignmentPair(end)
	return perstore.CheckSecondmentParent(child, parent, p.ParentOccupancy)
}

// assignmentPair 仅在服务端使用原段身份，不向接收店回传。
func (x *transferChange) assignmentPair(end time.Time) (orgfacts.Assignment, orgfacts.Assignment) {
	p, d := x.proof, x.proof.Target
	parent := formalAssignment(x.segment, x.job, fmt.Sprint(x.job.PersonID))
	id, _ := per.PlatformID(d.Store)
	child := orgfacts.Assignment{TenantID: x.Actor.TenantID, BookID: x.Actor.BookID, OrgID: id, Person: parent.Person, Employment: p.Job, Employer: p.Company,
		Kind: p.Axis, Segment: d.Segment, Share: p.Share, FTE: p.Amount, Occupancy: d.Occupancy, Position: d.Position, Quota: d.Quota, Worksite: d.Worksite,
		PayGroup: d.PayGroup, Payor: d.Payor, Currency: d.Currency, Period: orgfacts.Period{From: p.Day, Until: end.Format(time.DateOnly)}, Revision: x.source.RevisionNo, Evidence: x.source.ApprovalRef}
	return child, parent
}

// formalAssignment 从真实任职、雇佣及人员受控编号构造组织统计事实。
func formalAssignment(r *ent.HcmPerSegment, job *ent.HcmPerEmployment, person string) orgfacts.Assignment {
	return orgfacts.Assignment{TenantID: uint32(r.TenantID), BookID: r.OriginBookID, OrgID: uint32(r.OrgID), Person: person, Employer: job.EmployerKey, Employment: job.EmploymentNo,
		Kind: r.Kind, Segment: r.SegmentNo, Share: r.ShareKey, FTE: r.Fte, Occupancy: r.OccupancyKey, Position: r.PositionKey, Quota: r.QuotaKey, Worksite: r.WorksiteKey,
		PayGroup: r.PayGroup, Payor: r.PayorKey, Currency: r.Currency, Period: rosterSpan(r.ValidFrom, r.ValidUntil), Revision: r.RevisionID, Evidence: r.ProofRef}
}
