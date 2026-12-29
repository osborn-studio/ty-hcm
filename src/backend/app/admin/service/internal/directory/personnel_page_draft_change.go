// 改稿从原建单入口重算申请依据，旧审批和密封意见永不替换。
package directory

import (
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// pageAssignment 创建与改稿使用同一派出和接收选择。
func (x *workSession) pageAssignment(in *api.PersonnelAssignmentRequest) (*approvalTicket, error) {
	p := &perstore.TermProof{Axis: in.Kind, Day: in.EffectiveOn, Last: in.LastDay, Job: in.EmploymentNo, Service: "PER_ADDITIONAL", Authority: "LOCAL"}
	t, err := x.localTicket(in.ObjectId, in.ExpectedVersion, p)
	if err != nil {
		return nil, err
	}
	t.selectAssignment(in)
	return t, nil
}

// pageRelation 变更用工类型仍按实际期间确定涉及的全部岗位。
func (x *workSession) pageRelation(in *api.PersonnelRelationRequest) (*approvalTicket, error) {
	p := &perstore.TermProof{Axis: "RELATION", Day: in.EffectiveOn, Job: in.EmploymentNo, Service: "PER_MOVE", Value: in.Relation}
	t, err := x.localTicket(in.ObjectId, in.ExpectedVersion, p)
	if err != nil || in.PayGroup == "" {
		return t, err
	}
	t.body.Payroll = &movePayroll{Key: in.PayPolicyKey, Group: in.PayGroup, NewAmount: in.Amount != nil}
	if !t.moveOriginAllowed() {
		return nil, ErrForbidden
	}
	return t, nil
}

// newPageTicket 只接收正式建单支持的选择。
func (p *pageRevision) newPageTicket() (*approvalTicket, error) {
	switch q := p.q.Content.(type) {
	case *api.PageRevisionRequest_Move:
		return p.moveTicket(q.Move)
	case *api.PageRevisionRequest_Relation:
		return p.pageRelation(q.Relation)
	case *api.PageRevisionRequest_Assignment:
		return p.pageAssignment(q.Assignment)
	case *api.PageRevisionRequest_AssignmentEnd:
		return p.endTicketFor(q.AssignmentEnd)
	case *api.PageRevisionRequest_Exit:
		return p.exitDraft(q.Exit)
	}
	return nil, ErrInvalid
}

// prepareRevision 改稿不得替换工作、原发起门店或审批事项。
func (p *pageRevision) prepareRevision() (*termChange, error) {
	in := p.editInput()
	if in.GetEmploymentNo() != p.body.Term.Job {
		return nil, ErrConflict
	}
	t, err := p.newPageTicket()
	if err != nil {
		return nil, err
	}
	if t.body.Store != p.body.Store || t.body.Term.Axis != p.body.Term.Axis {
		return nil, ErrConflict
	}
	return p.reviewRevision(t, in)
}

// reviewRevision 在写入前再次计算本次完整依据。
func (p *pageRevision) reviewRevision(t *approvalTicket, in moveInput) (*termChange, error) {
	var err error
	// 现有规则再次核验工资、编制选择、交接、账套和日期。
	var v *termChange
	if exit := p.q.GetExit(); exit != nil {
		t.body.IssuedExit = p.req.Digest
		v, err = t.preparePageExit(exit)
	} else {
		v, err = t.preparePageMove(in)
	}
	if err != nil {
		return nil, err
	}
	return v, p.checkReplacement(v)
}

// checkReplacement 原单和本次选择均需要真实办理权限。
func (p *pageRevision) checkReplacement(v *termChange) error {
	doc := p.owners.docket
	v.bindChange(v)
	if v.body.Handover || !v.permit(v.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	// 锁内的实际工作、公司、本人和原单类型不能改变。
	if v.body.form() != p.row.FormKey || v.job.ID != valueOf(doc.EmploymentID) || v.job.PersonID != valueOf(doc.PersonID) || v.job.EmployerKey != doc.CompanyKey {
		return ErrConflict
	}
	return nil
}

// persistPage 只推进本修订版本，工作流的首次提交和重审都仍使用审批预览与确认。
func (p *pageRevision) persistPage(v *termChange) (*api.PersonnelApprovalReceipt, error) {
	version := fmt.Sprint(p.next.Version)
	cmd, err := p.workSession.record(p.req, version, "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = p.updateRevision(v); err != nil {
		return nil, err
	}
	if err = p.updatePageDoc(v, cmd); err != nil {
		return nil, err
	}
	// 日志只留版本和状态，实际内容密封在本次受理下。
	_, err = p.log(cmd, p.req.ObjectKey, workLog{Revision: p.row.RevisionNo, Before: p.row.Version, After: p.next.Version, Receipt: p.next.State})
	if err != nil {
		return nil, err
	}
	return p.replayRevision(version, p.next.State)
}

// updateRevision 仅保存服务端重算后的表单，不接受提交人、审批步骤及旧意见。
func (p *pageRevision) updateRevision(v *termChange) error {
	row := p.row
	u := p.Tx.HcmRevision.UpdateOne(row).Where(r.Version(row.Version), r.ApprovalState("DRAFT"), r.SubmittedAtIsNil(),
		r.OwnerBindingID(row.OwnerBindingID), r.OwnerMemberID(row.OwnerMemberID)).SetApprovalState(p.next.State).SetVersion(p.next.Version).SetUpdatedAt(p.Now)
	if v != nil {
		raw, err := json.Marshal(v.body.entryPayload)
		if err != nil {
			return err
		}
		u.SetPayload(raw)
	}
	return u.Exec(p.ctx)
}

// updatePageDoc 改稿只替换新内容的引用，删除时关闭待提交索引。
func (p *pageRevision) updatePageDoc(v *termChange, cmd *ent.HcmCommand) error {
	doc := p.owners.docket
	u := p.Tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.RevisionID(p.row.ID), d.OwnerEpoch(doc.OwnerEpoch), d.Stage("SUBMIT")).
		AddVersion(1).SetUpdatedAt(p.Now)
	if v == nil {
		return u.SetStage("CANCELLED").Exec(p.ctx)
	}
	// 新密封引用与最新接收侧范围一并替换。
	form, err := p.revisionForm(v, cmd)
	if err != nil {
		return err
	}
	u.SetBasisDigest(v.initialDigest()).SetForm(form).ClearOtherOrgID()
	if other := v.proof.OtherSide(); other != nil {
		id, err := moveOrgID(other.Store)
		if err != nil {
			return err
		}
		u.SetOtherOrgID(id)
	}
	return u.Exec(p.ctx)
}

// revisionForm 离职说明和交接一起密封，其他异动复用原原因存储。
func (p *pageRevision) revisionForm(v *termChange, cmd *ent.HcmCommand) ([]byte, error) {
	if in := p.q.GetExit(); in != nil {
		return v.sealedExitForm(cmd, in)
	}
	return v.pageMoveForm(cmd, p.editInput())
}
