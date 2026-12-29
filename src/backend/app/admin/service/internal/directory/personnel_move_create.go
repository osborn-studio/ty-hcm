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

// validMoveTarget 新办不接受以旧来源代填整笔异动。
func validMoveTarget(in *api.PersonnelMoveRequest) bool {
	if in.Promotion && in.Kind != "TRANSFER" {
		return false
	}
	if !validMoveAmount(in) || in.TargetKey != "" || in.TargetVersion != "" {
		return false
	}
	switch in.Kind {
	case "GRADE":
		return validGrade(in.Target)
	case "TRANSFER":
		return validTransferChoice(in.Target)
	default:
		return in.Target == nil && (in.Kind == "PROBATION" || in.Kind == "PAY")
	}
}

// validMoveAmount 只有调薪、核准换单位或币种可填新金额。
func validMoveAmount(in *api.PersonnelMoveRequest) bool {
	if in.PayPolicyKey != "" {
		return in.Kind == "TRANSFER" && per.TermReference(in.PayPolicyKey) && (in.Amount == nil || per.ValidSalaryAmount(in.GetAmount()))
	}
	if in.Kind == "PAY" || in.Kind == "TRANSFER" && in.Amount != nil {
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
	if !t.moveOriginAllowed() {
		return nil, ErrForbidden
	}
	return t, nil
}

// setMoveTarget 只保存不可变的 HR 选择，责任字段随后按业务日期核定。
func (t *approvalTicket) setMoveTarget(in *api.PersonnelMoveRequest) {
	p, s := t.body.Term, in.Target
	if s == nil {
		return
	}
	if in.Kind == "GRADE" {
		p.Axis, p.Value = "GRADE", s.Grade
		return
	}
	// 段号和占用引用由服务端生成，不允许经办人拼接他人原件。
	p.Axis, p.Service, p.Authority, p.Owner, p.Value = "TRANSFER", "PER_TRANSFER", "LOCAL", t.body.Owner, ""
	p.Target = &perstore.TransferTarget{Object: s.ObjectId, Occupancy: rand.Text(), SeatExempt: !s.GetOccupy()}
	d := p.Target
	d.Company, d.Store, d.Position, d.Relation, d.PayGroup, d.Segment = s.Company, t.entryStore(s.ObjectId), s.Position, s.Relation, s.PayGroup, rand.Text()
	t.body.Selection = &moveSelection{Promotion: in.Promotion, Department: s.DepartmentId, Kind: s.TransferType, PayrollKey: in.PayPolicyKey}
	if in.PayPolicyKey != "" || in.Amount != nil {
		t.body.Payroll = &movePayroll{Key: in.PayPolicyKey, NewAmount: in.Amount != nil}
	}
}

// moveInput 各正式入口保留完整原请求参与摘要，服务端固定的段号不参与幂等比较。
type moveInput interface {
	GetRequestId() string
	GetEmploymentNo() string
	GetExpectedVersion() string
	GetReason() string
}

// requestMove 同键异义拒绝，已受理的原请求只按当前权限回查。
func (t *approvalTicket) requestMove(in moveInput) (*api.PersonnelApprovalReceipt, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req := t.request("MOVE", in.GetRequestId(), "move:"+orgDigest(in.GetEmploymentNo()), nil)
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
func (t *approvalTicket) createMove(req flow.Request, in moveInput) (*api.PersonnelApprovalReceipt, error) {
	change, err := t.preparePageMove(in)
	if err != nil {
		return nil, err
	}
	return t.saveMove(change, req, in)
}

// preparePageMove 新建和改稿共用工作、版本、权限、密封及变动依据。
func (t *approvalTicket) preparePageMove(in moveInput) (*termChange, error) {
	job, err := t.Tx.HcmPerEmployment.Query().Where(j.TenantID(int64(t.Actor.TenantID)), j.EmploymentNo(in.GetEmploymentNo())).ForUpdate().Only(t.ctx)
	if err != nil {
		return nil, termLookupError(err)
	}
	t.body.Term.Company = job.EmployerKey
	if fmt.Sprint(job.Version) != in.GetExpectedVersion() || job.ExitRef != nil || job.OriginBookID != t.Actor.BookID {
		return nil, ErrConflict
	}
	// 只有核对工作版本后才封存本次受理的个人资料。
	if err = t.sealIntent(job, in); err != nil {
		return nil, err
	}

	return t.loadTerm()
}

// saveMove 按同一份核准工作与变动内容生成首修订、原单和经办。
func (t *approvalTicket) saveMove(change *termChange, req flow.Request, in moveInput) (*api.PersonnelApprovalReceipt, error) {
	t.bindChange(change)
	if t.body.Handover || !t.permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	// 原件仅在两侧权限均通过后生成。
	if err := t.createTermDraft(nil); err != nil {
		return nil, err
	}
	if !t.decode() {
		return nil, ErrConflict
	}
	return change.recordMove(req, in)
}

// recordMove 密封与登记、事件和原修订同成败。
func (v *termChange) recordMove(req flow.Request, in moveInput) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := v.workSession.record(req, fmt.Sprint(v.record.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	form, err := v.pageMoveForm(cmd, in)
	if err != nil {
		return nil, err
	}
	if err = v.registerMove(cmd, form); err != nil {
		return nil, err
	}
	_, err = v.log(cmd, caseRef(v.record.ID), workLog{Revision: v.Value.Number, After: 1, Receipt: "DRAFT"})
	return v.receipt(), err
}

// pageMoveForm 新建及改稿时都以本次命令密封原因。
func (v *termChange) pageMoveForm(cmd *ent.HcmCommand, in moveInput) ([]byte, error) {
	reason, err := perstore.RecordReason(v.ctx, v.Tx, cmd, in.GetReason())
	if err != nil {
		return nil, err
	}
	// 原单只保留密文引用。
	return json.Marshal(map[string]any{"kind": v.originalKind(in), "reasonId": fmt.Sprint(reason), "commandId": fmt.Sprint(cmd.ID)})
}

// registerMove 每份新修订都有当前经办，锁内核对本人后才允许登记。
func (v *termChange) registerMove(cmd *ent.HcmCommand, form []byte) error {
	t, r := v.approvalTicket, v.row
	// 原单门店始终取本次授权门店，提前结束派出支援不回写接收店。
	org, err := moveOrgID(v.body.Store)
	if err != nil {
		return err
	}
	row := v.moveDocketRow(r, form, org)
	// 只有实际接收一侧需要登记接收店。
	if err = v.setOtherOrg(row); err != nil {
		return err
	}
	d, err := row.Save(t.ctx)
	if err != nil {
		return err
	}
	t.owners = &caseOwners{docket: d}
	return t.recordHandler(cmd)
}

// moveOrgID 原单授权门店必须是平台可解析的组织号。
func moveOrgID(store string) (int64, error) {
	id, err := per.PlatformID(store)
	if err != nil {
		return 0, ErrConflict
	}
	return int64(id), nil
}

// moveDocketRow 组装异动登记索引，进度另由修订和执行计算。
func (v *termChange) moveDocketRow(r *ent.HcmRevision, form []byte, org int64) *ent.HcmPerDocketCreate {
	t := v.approvalTicket
	return t.Tx.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).
		SetRevisionID(r.ID).SetKind("MOVE").SetSubjectKey(v.subject).SetPersonID(v.job.PersonID).SetEmploymentID(v.job.ID).
		SetCompanyKey(v.job.EmployerKey).SetOrgID(org).SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).
		SetStage("SUBMIT").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(v.initialDigest()).SetForm(form)
}

// setOtherOrg 单侧异动没有接收店时不写入另一组织号。
func (v *termChange) setOtherOrg(row *ent.HcmPerDocketCreate) error {
	target := v.proof.OtherSide()
	if target == nil {
		return nil
	}
	id, err := per.PlatformID(target.Store)
	if err != nil {
		return ErrConflict
	}
	row.SetOtherOrgID(int64(id))
	return nil
}
