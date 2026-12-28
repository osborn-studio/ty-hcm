// 正式兼岗、支援从实际工作受理，只把经办选择写入本次修订。
package directory

import (
	"context"
	"crypto/rand"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CreateAssignment 原工作与接收选择锁内复核，不开放旧批准件入口。
func (w Workflow) CreateAssignment(ctx context.Context, in *api.PersonnelAssignmentRequest) (*api.PersonnelApprovalReceipt, error) {
	if !validAssignment(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), true, func(x *workSession) error {
		p := &perstore.TermProof{Axis: in.Kind, Day: in.EffectiveOn, Last: in.LastDay, Job: in.EmploymentNo, Service: "PER_ADDITIONAL", Authority: "LOCAL"}
		t, err := x.localTicket(in.ObjectId, in.ExpectedVersion, p)
		if err != nil {
			return err
		}
		// 在当前工作权限通过后，才能按选择解析接收门店。
		t.selectAssignment(in)
		out, err = t.requestMove(in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// validAssignment 兼岗才有独立份额与占用选择。支援的数量和占用凭据只能来自派出段。
func validAssignment(in *api.PersonnelAssignmentRequest) bool {
	if in == nil || !validIntent(in, in.EffectiveOn, in.LastDay) {
		return false
	}
	dep, err := per.PlatformID(in.DepartmentId)
	if err != nil || fmt.Sprint(dep) != in.DepartmentId || !per.TermReference(in.PositionKey) || !per.TermReference(in.TargetObjectId) || !per.TermReference(in.PayGroup) {
		return false
	}
	if in.Kind == "SECONDMENT" {
		return in.LastDay != "" && per.TermReference(in.ParentSegment) && in.Fte == "" && in.Occupy == nil && in.ExemptReason == ""
	}
	return validPartTime(in)
}

// validPartTime 零份额要明确给出。选择免占必须在本单填写原因。
func validPartTime(in *api.PersonnelAssignmentRequest) bool {
	_, err := per.Quantity(in.Fte)
	if in.Kind != "PART_TIME" || in.ParentSegment != "" || err != nil || in.Occupy == nil {
		return false
	}
	return in.GetOccupy() && in.ExemptReason == "" || !in.GetOccupy() && orgText(in.ExemptReason)
}

// validIntent 业务日期和工作版本必须有规范表示，禁止省略版本。
func validIntent(in moveInput, day, last string) bool {
	v, err := per.RecordID(in.GetExpectedVersion())
	if err != nil || fmt.Sprint(v) != in.GetExpectedVersion() || !orgText(in.GetReason()) {
		return false
	}
	_, err = per.BusinessPeriod(day, last)
	return err == nil && validKey(in.GetRequestId()) && per.TermReference(in.GetEmploymentNo())
}

// localTicket 先核本店资格，锁定工作后才有公司和接收侧资格判断。
func (x *workSession) localTicket(object, version string, p *perstore.TermProof) (*approvalTicket, error) {
	p.Store, p.Book = x.entryStore(object), fmt.Sprint(x.Actor.BookID)
	if x.me == nil || p.Store == "" {
		return nil, ErrForbidden
	}
	p.Owner = x.me.Person
	t := &approvalTicket{ticket: &ticket{workSession: x}}
	t.body.entryPayload = entryPayload{Owner: x.me.Person, Store: p.Store, Object: object, Key: rand.Text(), Version: version, Term: p,
		Data: &api.PersonnelDraftData{ArrivalDate: &p.Day}}
	if !t.moveOriginAllowed() {
		return nil, ErrForbidden
	}
	return t, nil
}

// selectAssignment 派出段引用可由经办选择，接收段及独立份额由服务端生成。
func (t *approvalTicket) selectAssignment(in *api.PersonnelAssignmentRequest) {
	p := t.body.Term
	t.body.AssignmentDept = in.DepartmentId
	p.Target = &perstore.TransferTarget{Object: in.TargetObjectId, Occupancy: rand.Text()}
	d := p.Target
	d.Store, d.Position, d.PayGroup, d.Segment = t.entryStore(in.TargetObjectId), in.PositionKey, in.PayGroup, rand.Text()
	if in.Kind == "PART_TIME" {
		d.SeatExempt = !in.GetOccupy()
		p.Share, p.Amount = rand.Text(), in.Fte
	} else {
		p.ParentSegment = in.ParentSegment
	}
}

// originalKind 保留原正式调动名称，单属性原单按核准轴登记。
func (v *termChange) originalKind(in moveInput) string {
	if q, ok := in.(*api.PersonnelMoveRequest); ok {
		return q.Kind
	}
	return v.proof.Axis
}

// sealIntent 同一雇主才可新增兼岗或支援，免占说明必须绑定实际员工。
func (t *approvalTicket) sealIntent(job *ent.HcmPerEmployment, in moveInput) error {
	switch q := in.(type) {
	case *api.PersonnelRelationRequest:
		return t.sealRelation(job, q)
	case *api.PersonnelMoveRequest:
		return t.sealMoveInput(job, q)
	case *api.PersonnelAssignmentEndRequest:
		return t.sealEndIntent()
	case *api.PersonnelAssignmentRequest:
		return t.sealAssignmentIntent(job, q)
	}
	return ErrInvalid
}

// sealEndIntent 提前结束不封存免占原因，但仍复核发起资格。
func (t *approvalTicket) sealEndIntent() error {
	if !t.permit(t.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	return nil
}

// sealAssignmentIntent 封存原因前先复核双方权限，不能给无权申请留下密文。
func (t *approvalTicket) sealAssignmentIntent(job *ent.HcmPerEmployment, in *api.PersonnelAssignmentRequest) error {
	p := t.body.Term
	d := p.Target
	d.Company, d.Relation = job.EmployerKey, job.RelationKind
	if d.Store == "" || p.Axis == "SECONDMENT" && d.Store == p.Store {
		return roles.ErrConflict
	}
	if !t.permit(t.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	return t.sealChoiceReason(job, in.ExemptReason)
}
