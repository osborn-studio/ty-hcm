// 跨公司调入按原工作批量锁定相交兼岗，原有支援必须先处理。
package directory

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferPart 原单摘要同时冻结兼岗版本、实占和核准依据。
type transferPart struct {
	Post  *ent.HcmPerSegment // 真实任职
	Basis []*ent.HcmPerBasis // 原审批责任
	Seats []*ent.HcmPerSeat  // 按有效期排序的实占
}

// readParts 相交集合只允许已经生效的兼岗。禁止把支援或未来预约截为空段。
func (x *transferChange) readParts(rows []*ent.HcmPerSegment) error {
	ids := make([]int64, 0, len(rows))
	byID := make(map[int64]*transferPart, len(rows))
	for _, row := range rows {
		if row.Kind != "PART_TIME" || !row.ValidFrom.Before(x.q.Day) {
			return roles.ErrConflict
		}
		ids = append(ids, row.ID)
		byID[row.ID] = &transferPart{Post: row}
		x.parts = append(x.parts, byID[row.ID])
	}
	// 依据及席位各自一次取全。
	if err := x.partFacts(ids, byID); err != nil {
		return err
	}
	return x.planParts()
}

// partFacts 只认原工作锁内读到的任职号，不按全局份额或单位号回查。
func (x *transferChange) partFacts(ids []int64, byID map[int64]*transferPart) error {
	facts, err := x.Tx.HcmPerBasis.Query().Where(b.TenantID(x.q.Tenant), b.SegmentIDIn(ids...), b.ReplacedByIsNil()).
		Order(ent.Asc(b.FieldID)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	for _, f := range facts {
		p := byID[f.SegmentID]
		p.Basis = append(p.Basis, f)
	}
	return x.partSeats(ids, byID)
}

// partSeats 每段实际占用按时间和主键排序，摘要不依赖查询计划。
func (x *transferChange) partSeats(ids []int64, byID map[int64]*transferPart) error {
	states := u.State("USED")
	if x.relationMove() {
		states = u.StateIn("USED", "RELEASED")
	}
	rows, err := x.Tx.HcmPerSeat.Query().Where(perstore.SeatPeriod, u.TenantID(x.q.Tenant), u.SegmentIDIn(ids...), states, u.SupersededByIsNil()).
		Order(ent.Asc(u.FieldValidFrom, u.FieldID)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		p := byID[*r.SegmentID]
		p.Seats = append(p.Seats, r)
	}
	return nil
}

// planParts 全部相交段都须在同一个模型内核对，实际交割只能涉及通过检查的原段。
func (x *transferChange) planParts() error {
	plan := TransferPlan{Ref: MoveRef{Day: x.proof.Day}}
	plan.Source = transferSource(x.job, plan.Ref)
	plan.Primary.Before = x.observedPost(x.segment, x.original)
	var posts []MovePost
	for _, p := range x.parts {
		if x.requiredBasis(p.Basis, p.Post.ValidUntil) != nil || !x.validOccupation(p) {
			return roles.ErrConflict
		}
		posts = append(posts, x.observedPost(p.Post, p.Seats))
	}
	// 同一原工作跨段去重，包含原主职，不混入接收工作。
	if err := plan.closeAssignments(posts, MovePost.storedAssignment); err != nil || len(plan.Ended) != len(posts) {
		return roles.ErrConflict
	}
	return nil
}

// validOccupation 实占按完整切片核实，免占按本人劳务及核准原因核实。
func (x *transferChange) validOccupation(p *transferPart) bool {
	if p.Post.SeatExempt {
		return x.proof.Target != nil && x.job.RelationKind == "LABOR" && len(p.Seats) == 0 && perstore.ExemptBasis(p.Post, p.Basis)
	}
	// 同一任职按额度版本预先切片，交接日可以落在任意一片。
	return p.Post.ExemptRef == nil && coveredOriginal(p.Post, p.Seats)
}

// checkExemptions 只在有免占时追加受控原因的摘要。
func (x *transferChange) checkExemptions() error {
	var refs []int64
	if x.segment.SeatExempt {
		refs = append(refs, *x.segment.ExemptRef)
	}
	if d := x.proof.Target; d.SeatExempt {
		refs = append(refs, *d.ExemptRef)
	}
	for _, p := range x.parts {
		if p.Post.SeatExempt {
			refs = append(refs, *p.Post.ExemptRef)
		}
	}
	// 两侧和所有原兼岗同一次核对，员工范围取原工作。
	if len(refs) == 0 {
		return nil
	}
	proofs, err := perstore.ExemptionReasons(x.ctx, x.Tx, x.job, refs)
	if err == nil {
		x.digest = orgDigest(x.digest, proofs)
	}
	return err
}

// observedPost 以切换当日的实际单位去重，其他片保持各自的版本和边界。
func (x *transferChange) observedPost(p *ent.HcmPerSegment, rows []*ent.HcmPerSeat) MovePost {
	m := MovePost{Job: p.EmploymentID, Company: x.job.EmployerKey, Kind: p.Kind, Number: p.SegmentNo, Position: p.PositionKey,
		Store: fmt.Sprint(p.OrgID), Share: p.ShareKey, FTE: p.Fte, Period: rosterSpan(p.ValidFrom, p.ValidUntil), Quota: p.QuotaKey, Exempt: p.SeatExempt}
	if p.DepartmentID != nil {
		m.Department = fmt.Sprint(*p.DepartmentID)
	}
	for _, r := range rows {
		if !r.ValidFrom.After(x.q.Day) && (r.ValidUntil == nil || r.ValidUntil.After(x.q.Day)) {
			m.Unit = r.UnitKey
		}
	}
	return m
}
