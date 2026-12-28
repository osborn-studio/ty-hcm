// 单店暂存隐藏接收侧资料，双侧经办和审批可核对前后事实。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// form 使用既有修订中已批准的业务类型。
func (p entryPayload) form() string {
	if p.Profile != nil {
		return "profile"
	}
	if p.History != nil {
		return "history"
	}
	if p.Term == nil {
		return "entry"
	}
	return p.assignmentForm()
}

// assignmentForm 各类变更分别使用已发布的审批路线。
func (p entryPayload) assignmentForm() string {
	if p.Term.Axis == "RESOLUTION" {
		return "resolution"
	}
	if p.Term.Axis == "EXIT" {
		return "exit"
	}
	// 额外任职和调动有各自的固定流程。
	if additionalAssignment(p.Term.Axis) || endAssignment(p.Term.Axis) {
		return "secondment"
	}
	if p.Term.Axis == "TRANSFER" {
		return "transfer"
	}
	return "term"
}

// bindTransfer 只保留批准接收行，不能由经办人指定。
func (p *entryPayload) bindTransfer(v *termChange) {
	if v.transfer == nil {
		return
	}
	d := p.Term.Target
	p.Segment, p.Data.OccupancyKey = d.Segment, &d.Occupancy
	p.TransferFrom, p.TransferTo = v.beforeTransfer(), transferView(v.proof, v.seat)
}

// transferView 审批展示的份额取自独立批准的接收单位。
func transferView(p perstore.TermProof, s perstore.SeatProof) *api.PersonnelAssignmentView {
	d := p.Target
	return &api.PersonnelAssignmentView{Company: d.Company, Store: d.Store, Position: d.Position, Worksite: d.Worksite,
		Quota: d.Quota, PayGroup: d.PayGroup, SegmentNo: d.Segment, ShareKey: s.Share, Payor: d.Payor, EffectiveOn: p.Day}
}

// showTransfer 只有具备完整经办权限的人可回读草稿。
func (t *approvalTicket) showTransfer(out *api.PersonnelApprovalReceipt) {
	if t.body.Handover || t.Value.State == "DRAFT" && !t.permit(t.me, "entry", "submit", "DRAFT") {
		out.HandoverOnly, out.SegmentNo = true, ""
		return
	}
	out.TransferFrom, out.TransferTo = t.body.TransferFrom, t.body.TransferTo
	out.AssignmentLast = t.body.Term.Last
	if t.execution != nil && t.execution.State == "APPLIED" {
		out.ReceivingEmploymentNo = t.receivingJob()
	}
}

// approvedSegment 冻结接收预约，普通异动仍核对原主职。
func (v *termChange) approvedSegment() string {
	if v.proof.Target != nil {
		return v.proof.Target.Segment
	}
	return v.segment.SegmentNo
}
