// 入职送审、终审和确认生效共享同一份候选及实际核对人复验规则。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// compareNameGroup 从本单密封来源重建，不以首行编号或局部可见范围代替整组。
func (t *approvalTicket) compareNameGroup(op *perstore.Takeover, h perstore.FirstMatch, frozen perstore.FrozenNames) error {
	in := nameRefreshInput{ticket: t, store: t.nameStore(), at: t.Now}
	st, err := in.rebuild(op.Docket, op.Names)
	if err != nil {
		return err
	}
	h.SetDigest = st.set.Digest()
	if st.src == nil || h.SetDigest == "" {
		return ErrConflict
	}
	// 只有当前仍为同一候选组，才有沿用原结论的可能。
	if h.Outcome != "CANDIDATES" || len(op.Names) == 0 || op.ConfirmNames(t.ctx, t.Tx, h, frozen) != nil {
		t.nameRefresh = &st
		return nil
	}
	return t.currentNameChecks(st)
}

// currentNameChecks 核对结论签署人的实际身份、授权及整组回避，不能用其他人的权限代替。
func (t *approvalTicket) currentNameChecks(st nameRefreshState) error {
	q := data.NameDispatch{Docket: t.owners.docket, Set: st.set, At: t.Now}
	valid, err := CurrentNameReviewers(t.ctx, t.Tx, q, st.rows)
	if err != nil {
		return err
	}
	// 未决项保持待核，已判异人的每项必须独立具备有效凭据。
	if valid {
		valid, err = data.CheckNameEvidence(t.ctx, t.Tx, st.set, passedNameRows(st.rows))
		if err != nil {
			return err
		}
	}
	if !valid {
		t.nameRefresh = &st
	}
	return nil
}

// passedNameRows 仅有异人结论的行需要逐项验凭，待核项在送审门槛统一拦截。
func passedNameRows(rows []*ent.HcmPerReview) []*ent.HcmPerReview {
	var passed []*ent.HcmPerReview
	for _, row := range rows {
		if nameReviewPassed(row) {
			passed = append(passed, row)
		}
	}
	return passed
}

// confirmNameRefresh 重派单独签署组摘要和原操作依据，旧预览不得直接执行其他动作。
func (t *approvalTicket) confirmNameRefresh(q *api.PersonnelApprovalAction, req flow.Request, write bool, base string) (*api.PersonnelApprovalReceipt, error) {
	st, d := t.nameRefresh, t.owners.docket
	proof := orgDigest("REDISPATCH", base, q.Action, d.Version, d.MatchEpoch, st.set.Digest())
	if !write {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if q.Proof != proof {
		return nil, ErrConflict
	}
	// 补核不生成批准或投递命令，修订和执行仍保持原步骤。
	req.ActionCode = "PER_REDISPATCH"
	return t.writeNameRefresh(req, *st, "COMPLETED")
}

// nameReplayRequest 补核没有生成原审批或派发命令，按实际命令域回查，仍由 prior 校验同人同请求。
func (t *approvalTicket) nameReplayRequest(req flow.Request) (flow.Request, error) {
	switch req.ActionCode {
	case "PER_SUBMIT", "PER_APPROVE", "PER_DISPATCH":
		check := req
		check.ActionCode = "PER_REDISPATCH"
		old, err := t.priorRow(check)
		if err != nil && !ent.IsNotFound(err) {
			return req, err
		}
		if old != nil {
			return check, nil
		}
	}
	return req, nil
}
