// 由经办直接录入，先查工作归属和权限，再生成原单、密封说明及经办记录。
package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// CreateMove 与审批共用锁序、主库受理回查和事务重试。
func (w Workflow) CreateMove(ctx context.Context, in *api.PersonnelMoveRequest) (*api.PersonnelApprovalReceipt, error) {
	if !validMove(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), true, func(x *workSession) error {
		t, err := x.moveTicket(in)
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

// validMove 不让转正夹带工资、任职、招聘来源或指定审批人。
func validMove(in *api.PersonnelMoveRequest) bool {
	if in == nil || !validKey(in.RequestId) || !per.TermReference(in.EmploymentNo) || !orgText(in.Reason) {
		return false
	}
	v, err := per.RecordID(in.ExpectedVersion)
	if err != nil || fmt.Sprint(v) != in.ExpectedVersion {
		return false
	}
	_, err = per.BusinessPeriod(in.EffectiveOn, in.EffectiveOn)
	if err != nil {
		return false
	}
	return validMoveTarget(in)
}

// validMoveTarget 核准目标与直接录入互斥，不接受额外的目标或金额。
func validMoveTarget(in *api.PersonnelMoveRequest) bool {
	if !validMoveAmount(in) {
		return false
	}
	if in.Kind == "GRADE" || in.Kind == "TRANSFER" {
		version, err := per.RecordID(in.TargetVersion)
		return err == nil && fmt.Sprint(version) == in.TargetVersion && per.TermReference(in.TargetKey)
	}
	return in.TargetKey == "" && in.TargetVersion == "" && (in.Kind == "PROBATION" || in.Kind == "PAY")
}

// validMoveAmount 只有调薪、核准换单位或币种可填新金额。
func validMoveAmount(in *api.PersonnelMoveRequest) bool {
	if in.PayPolicyKey != "" {
		return in.Kind == "TRANSFER" && per.TermReference(in.PayPolicyKey) && (in.Amount == nil || per.ValidSalaryAmount(in.GetAmount()))
	}
	if in.Kind == "PAY" {
		return per.ValidSalaryAmount(in.GetAmount())
	}
	return in.Amount == nil
}

// moveTicket 门店权限通过后才能查具体工作，主岗归属按生效日重查。
func (x *workSession) moveTicket(in *api.PersonnelMoveRequest) (*approvalTicket, error) {
	store := x.entryStore(in.ObjectId)
	if x.me == nil || store == "" {
		return nil, ErrForbidden
	}
	p := &perstore.TermProof{Book: fmt.Sprint(x.Actor.BookID), Job: in.EmploymentNo, Store: store, Day: in.EffectiveOn, Axis: "STATUS", Value: "REGULAR", Service: "PER_MOVE"}
	// 调薪不从申请人接收原金额、待遇版号或工资组。
	if in.Kind == "PAY" {
		p.Axis, p.Value = "PAY_BASIS", ""
	}
	t := &approvalTicket{ticket: &ticket{workSession: x}}
	t.body.entryPayload = entryPayload{Owner: x.me.Person, Store: store, Object: in.ObjectId, Key: rand.Text(), Version: in.ExpectedVersion, Term: p,
		Data: &api.PersonnelDraftData{ArrivalDate: &in.EffectiveOn}}
	t.setMoveTarget(in)
	if !t.permit(x.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	return t, nil
}

// setMoveTarget 使用既有核准目标读取器，不接收客户端指定的岗位和份额。
func (t *approvalTicket) setMoveTarget(in *api.PersonnelMoveRequest) {
	p := t.body.Term
	if in.TargetKey != "" {
		p.Axis, p.Service, p.Value = in.Kind, "", ""
		t.body.Key, t.body.Version = in.TargetKey, in.TargetVersion
	}
	if in.PayPolicyKey != "" {
		t.body.Payroll = &movePayroll{Key: in.PayPolicyKey, NewAmount: in.Amount != nil}
	}
}

// requestMove 同键异义拒绝，已受理的原请求只按当前权限回查。
func (t *approvalTicket) requestMove(in *api.PersonnelMoveRequest) (*api.PersonnelApprovalReceipt, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req := t.request("MOVE", in.RequestId, "move:"+orgDigest(in.EmploymentNo), nil)
	req.ActionCode, req.ActorKey = "PER_MOVE_CREATE", t.personnelActor(t.me.BindingID)
	req.Digest, err = perstore.MoveDigest(t.ctx, int64(t.Actor.TenantID), body)
	if err != nil {
		return nil, err
	}
	// 有效受理不能因原属性已经切段而再次创建。
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return t.moveReceipt(old)
	}
	return t.createMove(req, in)
}

// moveReceipt 仅原提交人仍获本店资格时回读，接手后禁止借旧请求查看。
func (t *approvalTicket) moveReceipt(cmd *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(cmd.ResultRef)
	if err != nil {
		return nil, ErrConflict
	}
	rows, err := t.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || !rows[0].registeredMove() || !rows[0].currentOwner() || !rows[0].permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	return rows[0].receipt(), nil
}

// createMove 公司由实际工作确定，禁止以其他账套或过期工作版本建稿。
func (t *approvalTicket) createMove(req flow.Request, in *api.PersonnelMoveRequest) (*api.PersonnelApprovalReceipt, error) {
	job, err := t.Tx.HcmPerEmployment.Query().Where(j.TenantID(int64(t.Actor.TenantID)), j.EmploymentNo(in.EmploymentNo)).ForUpdate().Only(t.ctx)
	if err != nil {
		return nil, termLookupError(err)
	}
	t.body.Term.Company = job.EmployerKey
	if fmt.Sprint(job.Version) != in.ExpectedVersion || job.ExitRef != nil || job.OriginBookID != t.Actor.BookID {
		return nil, ErrConflict
	}
	// 只允许调薪封存金额。
	if t.changesAmount() {
		if err = t.sealMoveSalary(job, in.GetAmount()); err != nil {
			return nil, err
		}
	}
	change, err := t.loadTerm()
	if err != nil {
		return nil, err
	}
	// 此后只保存核实后的来源，审核人不能换填工作。
	return t.saveMove(change, req, in)
}

// saveMove 按同一份核准工作与变动内容生成首修订、原单和经办。
func (t *approvalTicket) saveMove(change *termChange, req flow.Request, in *api.PersonnelMoveRequest) (*api.PersonnelApprovalReceipt, error) {
	t.bindChange(change)
	if t.body.Handover || !t.permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	if in.TargetKey != "" {
		if err := change.moveSubject(); err != nil {
			return nil, err
		}
	}
	// 原件仅在两侧权限均通过后生成。
	if err := t.createTermRevision(nil); err != nil {
		return nil, err
	}
	if !t.decode() {
		return nil, ErrConflict
	}
	return change.recordMove(req, in)
}

// recordMove 密封与登记、事件和原修订同成败。
func (v *termChange) recordMove(req flow.Request, in *api.PersonnelMoveRequest) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := v.workSession.record(req, fmt.Sprint(v.record.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	reason, err := perstore.RecordReason(v.ctx, v.Tx, cmd, in.Reason)
	if err != nil {
		return nil, err
	}
	// 原单只保留密文引用。
	form, err := json.Marshal(map[string]any{"kind": in.Kind, "reasonId": fmt.Sprint(reason), "commandId": fmt.Sprint(cmd.ID)})
	if err != nil {
		return nil, err
	}
	if err = v.registerMove(cmd, form); err != nil {
		return nil, err
	}
	_, err = v.log(cmd, caseRef(v.record.ID), workLog{Revision: v.Value.Number, After: 1, Receipt: "DRAFT"})
	return v.receipt(), err
}

// registerMove 每份新修订都有当前经办，锁内核对本人后才允许登记。
func (v *termChange) registerMove(cmd *ent.HcmCommand, form []byte) error {
	t, r := v.approvalTicket, v.row
	row := t.Tx.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).
		SetRevisionID(r.ID).SetKind("MOVE").SetSubjectKey(v.subject).SetPersonID(v.job.PersonID).SetEmploymentID(v.job.ID).
		SetCompanyKey(v.job.EmployerKey).SetOrgID(v.segment.OrgID).SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).
		SetStage("SUBMIT").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(v.digest).SetForm(form)
	// 只有实际接收一侧需要登记接收店。
	if target := v.proof.OtherSide(); target != nil {
		id, err := per.PlatformID(target.Store)
		if err != nil {
			return ErrConflict
		}
		row.SetOtherOrgID(int64(id))
	}
	d, err := row.Save(t.ctx)
	if err != nil {
		return err
	}
	t.owners = &caseOwners{docket: d}
	return t.recordHandler(cmd)
}
