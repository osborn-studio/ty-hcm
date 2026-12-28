// 待补证按原单经办授权处理。只升同名组代，不改变审批、到岗阶段或原批准载荷。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// nameSupplementPlan 从本代所有待补证行生成，不能遗漏、重复或替换任务。
type nameSupplementPlan struct {
	data.NameSupplementWrite                   // 逐候选核实依据
	document                 *api.NameDocument // 仅姓名更正可另交本人证件
}

// answerSupplement 先验经办的重复请求，然后按仍有效的退补集合核准新请求。
func (t *approvalTicket) answerSupplement(q *api.PersonnelApprovalAction, write bool, rows []*ent.HcmPerReview) (*api.PersonnelApprovalReceipt, error) {
	if !validApproval(q, write) || q.Action != "REDISPATCH" || len(q.NameSupplements) == 0 || q.TakeoverMemberId != 0 || q.ExecutionVersion != "" {
		return nil, ErrConflict
	}
	req := t.request("REDISPATCH", q.RequestId, caseRef(t.record.ID), q)
	req.ActionCode, req.ActorKey = "PER_REDISPATCH", t.personnelActor(t.me.BindingID)
	if write {
		old, err := t.prior(req)
		if err != nil {
			return nil, err
		}
		if old != nil {
			return t.receipt(), nil
		}
	}
	// 预览与写入都锁内重建全集，不能把退补资料贴到新出现的候选。
	st, err := t.supplementGroup(q, rows)
	if err != nil {
		return nil, err
	}
	return t.confirmSupplement(q, req, st)
}

// supplementGroup 批准后仍只允许待到岗或可恢复的在办单，姓名更正须有本稿本人证件。
func (t *approvalTicket) supplementGroup(q *api.PersonnelApprovalAction, rows []*ent.HcmPerReview) (nameRefreshState, error) {
	d := t.owners.docket
	if d.Kind != "IDENTITY" && q.NameDocument != nil || d.Kind == "ENTRY" && !nameRefreshStage(t.row.ApprovalState, d.Stage) {
		return nameRefreshState{}, ErrConflict
	}
	if d.Kind == "IDENTITY" && q.NameDocument == nil && !data.HasNameDocument(t.ctx, t.Tx, d) {
		return nameRefreshState{}, ErrConflict
	}
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
	// 仍按原单密封资料重查，不从补充说明更新查重条件。
	st, err := in.rebuild(d, rows)
	if err != nil {
		return st, err
	}
	if st.changed || len(rows) != len(st.set.Rows) || st.set.Digest() == "" {
		return st, ErrConflict
	}
	st.supplement, err = planNameSupplement(q, st)
	return st, err
}

// planNameSupplement 同一候选组一起重派，原有同人意见不得借退补变为待核。
func planNameSupplement(q *api.PersonnelApprovalAction, st nameRefreshState) (*nameSupplementPlan, error) {
	pending := map[int64]*ent.HcmPerReview{}
	digest := st.set.Digest()
	for _, r := range st.rows {
		if r.SetDigest == nil || *r.SetDigest != digest || int64(r.Generation) != st.set.Epoch {
			return nil, ErrConflict
		}
		if needsNameProof(r) {
			pending[r.ID] = r
		} else if r.State == "RETURNED" {
			return nil, ErrConflict
		}
	}
	// 一次重派要覆盖本代全部退补要求。
	if len(pending) != len(q.NameSupplements) {
		return nil, ErrConflict
	}
	return collectNameProof(q, pending)
}

// collectNameProof 只按锁定的核对行反查候选，不接受经办传入另一人的标识。
func collectNameProof(q *api.PersonnelApprovalAction, pending map[int64]*ent.HcmPerReview) (*nameSupplementPlan, error) {
	plan := &nameSupplementPlan{document: q.NameDocument}
	plan.Notes, plan.Reviews = map[int64]string{}, map[int64]int64{}
	// 逐行消费任务，重复上报同一行会被拒绝。
	for _, item := range q.NameSupplements {
		r := pending[item.GetReviewId()]
		if !validSupplementRow(r, item) {
			return nil, ErrConflict
		}
		plan.Notes[*r.CandidateID], plan.Reviews[*r.CandidateID] = item.Basis, r.ID
		delete(pending, r.ID)
	}
	return plan, nil
}

// validSupplementRow 原退补凭据、任务版本和实际说明缺一不可。
func validSupplementRow(r *ent.HcmPerReview, item *api.NameSupplement) bool {
	return r != nil && r.ProofID != nil && r.ReasonRef != nil && r.CandidateID != nil && r.Version == item.Expected && r.Generation == item.Generation && validNameNote(item.Basis)
}

// confirmSupplement 证明绑定原单状态、组代、全部退补任务和补证内容。
func (t *approvalTicket) confirmSupplement(q *api.PersonnelApprovalAction, req flow.Request, st nameRefreshState) (*api.PersonnelApprovalReceipt, error) {
	d := t.owners.docket
	proof := orgDigest("NAME_SUPPLEMENT", t.row.ID, t.row.Version, d.ID, d.Version, d.OwnerEpoch, d.MatchEpoch, st.set.Digest(), q.NameSupplements, q.NameDocument)
	if q.RequestId == "" {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if q.Proof != proof {
		return nil, ErrConflict
	}
	return t.writeNameRefresh(req, st, "COMPLETED")
}

// storeSupplement 补交原件只写独立用途。说明、证据、派发和旧代关闭必须同事务完成。
func (t *approvalTicket) storeSupplement(cmd *ent.HcmCommand, plan *nameSupplementPlan) error {
	d := t.owners.docket
	plan.Actor, plan.Command = workActor(t.me), cmd
	if plan.document != nil {
		if d.Kind != "IDENTITY" || t.body.Profile == nil || len(t.body.Profile.Works) == 0 {
			return ErrConflict
		}
		input := data.NameDocumentWrite{Case: d.CaseID, Work: t.body.Profile.Works[0].Work, Command: cmd.ID, Actor: plan.Actor, At: t.Now, Document: plan.document}
		store := t.profileNameStore()
		store.Session = t.Actor
		if err := store.SaveNameDocument(t.ctx, t.Tx, input); err != nil {
			return err
		}
	}
	return plan.Save(t.ctx, t.Tx, d)
}
