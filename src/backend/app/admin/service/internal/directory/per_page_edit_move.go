// 按原件反向投影实际填报项，生成的段号、内部额度和薪资密文均不输出。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
)

// editMove 原单只允许一种办理内容。
func (c *comparison) editMove() error {
	p, q := c.body.Term, c.out.Draft
	switch p.Axis {
	case "PART_TIME", "SECONDMENT":
		q.Content = &api.PageRevisionRequest_Assignment{Assignment: c.editAssignment()}
	case "END_PART", "END_SUPPORT":
		q.Content = &api.PageRevisionRequest_AssignmentEnd{AssignmentEnd: &api.PersonnelAssignmentEndRequest{
			ObjectId: c.body.Object, EmploymentNo: p.Job, ExpectedVersion: c.body.Version, SegmentNo: p.Segment, LastDay: p.Last, Reason: c.detail.GetReason()}}
	// 用工类型的免占范围和普通调动的选择分别重建。
	case "RELATION":
		q.Content = &api.PageRevisionRequest_Relation{Relation: c.editRelation()}
	default:
		q.Content = &api.PageRevisionRequest_Move{Move: c.editOrdinary()}
	}
	return c.editExemption(q)
}

// editExemption 只从原申请引用读取免占原因，不接受前端指定原件。
func (c *comparison) editExemption(q *api.PageRevisionRequest) error {
	id, dest := c.exemptionTarget(q)
	if dest == nil {
		return nil
	}
	value, err := perstore.DraftExemption(c.ctx, c.Tx, c.job, id)
	if err != nil {
		return err
	}
	*dest = value
	return c.logPageSecret(id, "EXEMPT_REASON")
}

// exemptionTarget 支援不复用原任职段的免占说明。
func (c *comparison) exemptionTarget(q *api.PageRevisionRequest) (int64, *string) {
	var id int64
	var dest *string
	switch {
	case c.body.RelationExempt != nil && q.GetRelation() != nil:
		id, dest = c.body.RelationExempt.Ref, &q.GetRelation().ExemptReason
	case c.body.Term.Target != nil && c.body.Term.Target.SeatExempt:
		id = valueOf(c.body.Term.Target.ExemptRef)
		// 兼岗说明和调岗说明分属不同的申请内容。
		if q.GetAssignment() != nil && q.GetAssignment().Kind == "PART_TIME" {
			dest = &q.GetAssignment().ExemptReason
		}
		if q.GetMove().GetTarget() != nil {
			dest = &q.GetMove().Target.ExemptReason
		}
	}
	return id, dest
}

// editAssignment 支援只给派出段，兼岗才允许自带份额和占用选择。
func (c *comparison) editAssignment() *api.PersonnelAssignmentRequest {
	p := c.body.Term
	q := &api.PersonnelAssignmentRequest{ObjectId: c.body.Object, EmploymentNo: p.Job, ExpectedVersion: c.body.Version,
		EffectiveOn: p.Day, LastDay: p.Last, Kind: p.Axis, Reason: c.detail.GetReason(), TargetObjectId: p.Target.Object, DepartmentId: c.body.AssignmentDept,
		PositionKey: p.Target.Position, PayGroup: p.Target.PayGroup}
	if p.Axis == "PART_TIME" {
		q.Fte, q.Occupy = p.Amount, proto.Bool(!p.Target.SeatExempt)
	} else {
		q.ParentSegment = p.ParentSegment
	}
	return q
}

// editRelation 保存时占用选择和免占范围不能互相代替。
func (c *comparison) editRelation() *api.PersonnelRelationRequest {
	p := c.body.Term
	q := &api.PersonnelRelationRequest{ObjectId: c.body.Object, EmploymentNo: p.Job, ExpectedVersion: c.body.Version,
		EffectiveOn: p.Day, Reason: c.detail.GetReason(), Relation: p.Value, Occupy: proto.Bool(c.body.RelationExempt == nil)}
	if g := c.body.Payroll; g != nil {
		q.PayGroup, q.PayPolicyKey = g.Group, g.Key
	}
	if r := c.body.RelationExempt; r != nil {
		q.ExemptSegments = r.Segments
	}
	return q
}

// editOrdinary 申请类型和后端变动轴不同，按实际请求类型还原。
func (c *comparison) editOrdinary() *api.PersonnelMoveRequest {
	p := c.body.Term
	kind := map[string]string{"STATUS": "PROBATION", "PAY_BASIS": "PAY", "GRADE": "GRADE", "TRANSFER": "TRANSFER"}[p.Axis]
	q := &api.PersonnelMoveRequest{ObjectId: c.body.Object, EmploymentNo: p.Job, ExpectedVersion: c.body.Version, EffectiveOn: p.Day, Reason: c.detail.GetReason(), Kind: kind}
	if p.Axis == "GRADE" {
		q.Target = &api.PersonnelMoveTarget{Grade: p.Value}
	}
	// 调动只从已确认的选择中取目标，不借用原岗位代填。
	if d, s := p.Target, c.body.Selection; d != nil && s != nil {
		q.Promotion = s.Promotion
		q.PayPolicyKey = s.PayrollKey
		q.Target = &api.PersonnelMoveTarget{Company: d.Company, ObjectId: d.Object, DepartmentId: s.Department, Position: d.Position,
			Relation: d.Relation, PayGroup: d.PayGroup, Occupy: proto.Bool(!d.SeatExempt), TransferType: s.Kind}
	}
	return q
}
