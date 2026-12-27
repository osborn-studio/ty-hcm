// 离职替代从有效原单派生，先核查资格，再将另单、原件和待办同时提交。
package directory

import (
	"encoding/json"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// requestReplacement 预览只读。核实证据、失权依据、经办身份及审批规则任一过期都不能提交。
func (t *entryExecution) requestReplacement(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	v, err := t.replacementBasis(0)
	if err != nil {
		return nil, err
	}
	link, review, err := v.findReview()
	if err != nil {
		return nil, err
	}
	review.Applicant = workActor(t.me)
	if err = v.eligibleReplacement(review); err != nil {
		return nil, err
	}
	return v.signReplacement(q, req, link, write)
}

// signReplacement 核实的原件、当次办理身份和规则均参与预览签名。
func (v *replacementCheck) signReplacement(q *api.PersonnelApprovalAction, req flow.Request, link *replacementLink, write bool) (*api.PersonnelApprovalReceipt, error) {
	t := v.entryExecution
	var rules []string
	for _, r := range t.rulesPER {
		rules = append(rules, orgDigest(r.row.ID, r.rule))
	}
	t.proof = orgDigest(t.Guard, q.Action, link, workActor(t.me), rules, t.me.Rows)
	if !write {
		return v.replacementReceipt(t.previewReceipt()), nil
	}
	if q.Proof != t.proof {
		return nil, ErrConflict
	}
	return v.submitReplacement(link, req)
}

// submitReplacement 申请人不继承任何旧批准。当前版本重新选取规则、建立审批池并占用在办。
func (v *replacementCheck) submitReplacement(link *replacementLink, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	draft := &approvalTicket{ticket: &ticket{workSession: v.workSession}}
	payload, err := v.replacementPayload(v.me.Person, link)
	if err != nil {
		return nil, err
	}
	draft.body.entryPayload = payload
	if err := draft.createTermDraft(nil); err != nil {
		return nil, err
	}
	if err := v.registerReplacement(draft, link); err != nil {
		return nil, err
	}
	// 重新装配，保证与普通审批使用同一套历史身份和回避关系。
	t, err := v.replacementTicket(draft.record.ID)
	if err != nil {
		return nil, err
	}
	return t.prepareReplacement(req)
}

// prepareReplacement 复用真实审批规则、字段版本与双向冲突复核。
func (t *approvalTicket) prepareReplacement(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	if !t.canAct("SUBMIT") {
		return nil, ErrForbidden
	}
	if err := t.selectRule(); err != nil {
		return nil, err
	}
	if err := t.prepareDocketVersions(t.owners.docket); err != nil {
		return nil, err
	}
	if err := perstore.CheckDocket(t.ctx, t.Tx, t.owners.docket, "SUBMIT"); err != nil {
		return nil, err
	}
	return t.sendReplacement(req)
}

// registerReplacement 新经办只取得另单，不覆盖原办理指针和工作。
func (v *replacementCheck) registerReplacement(t *approvalTicket, link *replacementLink) error {
	d := v.registered.Docket
	raw, err := json.Marshal(link)
	if err != nil {
		return err
	}
	return v.Tx.HcmPerDocket.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(t.record.ID).SetRevisionID(t.row.ID).
		SetRootCaseID(d.RootCaseID).SetParentRevisionID(d.RevisionID).SetKind("EXIT_REPLACE").SetSubjectKey(d.SubjectKey).
		SetPersonID(*d.PersonID).SetEmploymentID(*d.EmploymentID).SetCompanyKey(d.CompanyKey).SetOrgID(d.OrgID).
		SetOwnerMember(t.row.OwnerMemberID).SetOwnerBindingID(t.row.OwnerBindingID).SetStage("SUBMIT").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(orgDigest(link)).SetForm(raw).Exec(v.ctx)
}

// sendReplacement 审批动作仍为 SUBMIT，请求号独立属于 PER_EXIT_REPLACE。
func (t *approvalTicket) sendReplacement(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	q := &api.PersonnelApprovalAction{Action: "SUBMIT"}
	move, err := t.docketMove(q)
	if err != nil {
		return nil, err
	}
	before := t.Value.Version
	if err = t.persistMove(move, q); err != nil {
		return nil, err
	}
	return t.finishApproval(req, before)
}

// replacementTicket 限定当前账套且只返回实际申请人的关联单。
func (t *entryExecution) replacementTicket(id int64) (*approvalTicket, error) {
	rows, err := t.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].owners == nil || rows[0].Value.Owner != workActor(t.me) {
		return nil, ErrConflict
	}
	child := rows[0]
	if child.body.Replacement == nil || child.body.Replacement.Revision != t.row.ID {
		return nil, ErrConflict
	}
	return child, nil
}

// repeatReplacement 按首次命令回读另单，旧请求不得再生成一个审批池。
func (t *entryExecution) repeatReplacement(ref string) (*api.PersonnelApprovalReceipt, error) {
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil {
		return nil, ErrConflict
	}
	r, err := t.Tx.HcmRevision.Get(t.ctx, id)
	if err != nil {
		return nil, err
	}
	child, err := t.replacementTicket(r.CaseID)
	if err != nil {
		return nil, err
	}
	return child.receipt(), nil
}
