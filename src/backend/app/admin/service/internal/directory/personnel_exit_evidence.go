// 从核实事件和真实参与记录还原独立核实关系，原执行或失权依据变化须重新核实。
package directory

import (
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// replacementLink 由服务器冻结，客户端不能另填原单、依据或核实人。
type replacementLink struct {
	SourceDay string // 最初受控来源的生效日，用于核查核准件。
	LastDay   string // 当前已批准生效的实际最后工作日。
	Case      int64  // 被替代的原单。
	Revision  int64  // 被替代的修订。
	Evidence  int64  // 采用的独立核实证据。
	Digest    string // 当时的失权和未办核查摘要。
}

// findReview 仅接受对应执行版本、代次、截止及实际核实人的同一命令。
func (v *replacementCheck) findReview() (*replacementLink, perstore.ExitSubstitution, error) {
	q := perstore.ExitSubstitution{Original: v.Value.Owner, At: v.Now, Zone: v.team.Book.TimeZone, Aliases: v.aliases,
		Proof: v.originalProof(), Loss: v.bindingEnd, Handlers: v.closing.Parties.Handlers}
	d := v.registered.Docket
	key := fmt.Sprintf("EXIT_VERIFY-%d-%d", v.execution.ID, v.verified.Generation)
	ev, err := v.Tx.HcmPerEvidence.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID),
		e.EventKey(key), e.Digest(orgDigest(v.verified))).Order(ent.Desc(e.FieldID)).First(v.ctx)
	if ent.IsNotFound(err) {
		return nil, q, ErrConflict
	}
	if err != nil {
		return nil, q, err
	}
	// 原件摘要不足以代替核实参与人签名。
	var seen exitVerification
	if json.Unmarshal(ev.Basis, &seen) != nil || seen != v.verified || ev.PrincipalKey != nil {
		return nil, q, ErrConflict
	}
	link := v.linkEvidence(ev)
	err = v.reviewSigners(ev, &q)
	return link, q, err
}

// reviewSigners 同一次有效核实的全部参与者须回避，改期前的历史签署只作审计。
func (v *replacementCheck) reviewSigners(ev *ent.HcmPerEvidence, q *perstore.ExitSubstitution) error {
	d := v.registered.Docket
	rows, err := v.currentReviewers(d, ev)
	if err != nil {
		return err
	}
	for _, r := range rows {
		q.Reviewers = append(q.Reviewers, r.RolePersonKey)
		if r.RolePrincipalKey != nil {
			q.Reviewers = append(q.Reviewers, *r.RolePrincipalKey)
		}
		// 本次独立核实为本人签署，不允许错绑参与方。
		if r.CommandID == ev.CommandID && r.RoleMemberID == ev.MemberID && r.RoleBindingID == ev.BindingID && r.RolePersonKey == ev.ActorKey && r.RolePrincipalKey == nil {
			q.Reviewer = flow.Actor{MemberID: uint32(ev.MemberID), BindingID: ev.BindingID, PersonKey: ev.ActorKey}
		}
	}
	if !v.replacementPermit(q.Reviewer, "VERIFY_EXIT_REPLACEMENT") {
		return ErrConflict
	}
	return nil
}

// eligibleReplacement 经办须同时具备本门店离职及替代资格。
func (v *replacementCheck) eligibleReplacement(q perstore.ExitSubstitution) error {
	if !v.replacementPermit(q.Applicant, "EXIT_REPLACE") || !v.permit(v.team.Members[q.Applicant.MemberID], "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	if !v.locked.AcceptReplacement(q) {
		return ErrForbidden
	}
	return nil
}

// currentReviewers 按同一执行代、截止和失权证据查齐共同签署的原始命令。
func (v *replacementCheck) currentReviewers(d *ent.HcmPerDocket, ev *ent.HcmPerEvidence) ([]*ent.HcmPerInvolvement, error) {
	var ids []int64
	err := v.Tx.HcmPerEvidence.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID),
		e.EventKey(ev.EventKey), e.Digest(ev.Digest)).Select(e.FieldCommandID).Scan(v.ctx, &ids)
	if err != nil {
		return nil, err
	}
	return v.Tx.HcmPerInvolvement.Query().Where(i.TenantID(d.TenantID), i.BookID(d.BookID), i.CaseID(d.CaseID), i.RevisionID(d.RevisionID), i.RoleCode("REVIEW"), i.CommandIDIn(ids...)).All(v.ctx)
}
