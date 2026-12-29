// 无合格核对人挂起的同名组由现任经办正式重查来源后重派，不新增审批步骤。
package directory

import (
	"context"
	"errors"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/flow"
)

// ErrNameReviewersMissing 只向获权的经办人说明补派所需条件。
var ErrNameReviewersMissing = errors.New("缺少合格的同名核对人")

// redispatchName 只对受阻同名组重派，预览和确认使用同一企业锁和版本。
func (w Workflow) redispatchName(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		rows, err := x.nameTickets(id)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrNotFound
		}
		out, err = rows[0].answerRedispatch(q, write)
		return err
	})
	return out, err
}

// answerRedispatch 校验当前经办、原单版本和受阻组生成，写入时留真实命令。
func (t *approvalTicket) answerRedispatch(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if !t.redispatchAllowed(q) && !t.independentRedispatch(q) {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	in := nameRefreshInput{ticket: t, at: t.Now}
	active, err := in.active(d)
	if err != nil {
		return nil, err
	}
	// 退补必须先核实经办说明，不能借受阻重派覆盖原退补项。
	if t.row.FormKey == "review" || len(q.NameSupplements) > 0 || q.NameDocument != nil || slices.ContainsFunc(active, needsNameProof) {
		return t.answerSupplement(q, write, active)
	}
	if slices.ContainsFunc(active, func(r *ent.HcmPerReview) bool { return r.State == "PENDING" }) {
		return t.pendingRedispatch(q, write, active)
	}
	return t.retryBlockedNames(q, write, d)
}

// retryBlockedNames 仅本代无人接单且已补入合格人员时恢复派发。
func (t *approvalTicket) retryBlockedNames(q *api.PersonnelApprovalAction, write bool, d *ent.HcmPerDocket) (*api.PersonnelApprovalReceipt, error) {
	rows, ids, err := t.blockedGroup(d)
	if err != nil {
		return nil, err
	}
	st, err := t.availableReviewers(d, rows)
	if err != nil {
		return nil, err
	}
	// 确认凭据绑定原单版本、组代和受阻行集合，不能跨页沿用。
	return t.confirmRedispatch(q, write, st, ids)
}

// confirmRedispatch 预览只签当前候选，失效页不能派发或推进审批。
func (t *approvalTicket) confirmRedispatch(q *api.PersonnelApprovalAction, write bool, st nameRefreshState, ids []int64) (*api.PersonnelApprovalReceipt, error) {
	d := t.owners.docket
	proof := orgDigest("REDISPATCH", q.Action, q.CaseId, q.RevisionNo, q.ExpectedVersion, q.Generation, d.ID, d.Version, d.MatchEpoch, ids, t.row.Version, st.set.Digest(), st.pools)
	if !write {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if q.Proof != proof {
		return nil, ErrConflict
	}
	// 原单送审重试沿用原请求号，不能同时受理审批。
	if q.Action == "SUBMIT" {
		req, err := t.approvalCommand(q)
		if err != nil {
			return nil, err
		}
		return t.writeNameRefresh(req, st, "BLOCKED")
	}
	return t.commitRedispatch(q, st)
}

// redispatchAllowed 只允许本单现任经办按当前版本和代次发起。
func (t *approvalTicket) redispatchAllowed(q *api.PersonnelApprovalAction) bool {
	if t.me == nil || t.owners == nil || q.RevisionNo != fmt.Sprint(t.Value.Number) ||
		q.ExpectedVersion != fmt.Sprint(t.Value.Version) || q.Generation != t.Value.Generation {
		return false
	}
	if t.row.FormKey == "review" {
		return t.rosterSupplementAllowed()
	}
	if t.row.FormKey == "profile" {
		return t.profileRedispatchAllowed()
	}
	return t.row.FormKey == "entry" && t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT")
}

// commitRedispatch 同请求重放回执，首次写入真实命令后重建受阻组。
func (t *approvalTicket) commitRedispatch(q *api.PersonnelApprovalAction, st nameRefreshState) (*api.PersonnelApprovalReceipt, error) {
	req := t.request("REDISPATCH", q.RequestId, caseRef(t.record.ID), q)
	req.ActionCode, req.ActorKey = "PER_REDISPATCH", t.personnelActor(t.me.BindingID)
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return t.receipt(), nil
	}
	return t.writeNameRefresh(req, st, "COMPLETED")
}

// writeNameRefresh 只登记本次请求，不创建审批或执行结果，重派失败整笔回滚。
func (t *approvalTicket) writeNameRefresh(req flow.Request, st nameRefreshState, outcome string) (*api.PersonnelApprovalReceipt, error) {
	d := t.owners.docket
	cmd, err := t.workSession.record(req, fmt.Sprint(t.row.ID), outcome)
	if err != nil {
		return nil, err
	}
	if st.supplement != nil {
		if err = t.storeSupplement(cmd, st.supplement); err != nil {
			return nil, err
		}
	}
	// 仅失去部分来源时保持当前代，其余情形按最新全集重派。
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now, cmd: cmd.ID}
	if err = in.applyRefresh(d, st); err != nil {
		return nil, err
	}
	_, err = t.log(cmd, caseRef(d.CaseID), workLog{Revision: t.Value.Number, Receipt: "NAME_REISSUE"})
	return t.receipt(), err
}

// applyRefresh 各来源共用原单事务，按本来用途重建待办和证件引用。
func (in nameRefreshInput) applyRefresh(d *ent.HcmPerDocket, st nameRefreshState) error {
	if st.pools != nil && !st.pools.Renew {
		return in.closeLostPools(d, st.pools)
	}
	switch in.ticket.row.FormKey {
	case "review":
		return in.replaceRosterNames(d, st.rows)
	case "profile":
		return in.replaceProfileNames(d, st.rows, in.cmd)
	default:
		return in.redispatch(d, st)
	}
}

// blockedGroup 只接受当前代全为受阻且无未结任务池的同名组。
func (t *approvalTicket) blockedGroup(d *ent.HcmPerDocket) ([]*ent.HcmPerReview, []int64, error) {
	// 独立处置的无人退回没有签核人与结论，补足权限后由经办重新请人核对。
	retry := hcmperreview.Or(hcmperreview.State("BLOCKED"), hcmperreview.And(hcmperreview.State("RETURNED"),
		hcmperreview.ReasonRefNotNil(), hcmperreview.VerdictIsNil(), hcmperreview.CheckCommandIDIsNil(), hcmperreview.ProofIDIsNil()))
	rows, err := t.Tx.HcmPerReview.Query().Where(hcmperreview.TenantID(d.TenantID), hcmperreview.BookID(d.BookID),
		hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME"), hcmperreview.MatchEpoch(d.MatchEpoch),
		retry).Order(hcmperreview.ByID()).All(t.ctx)
	if err != nil || len(rows) == 0 {
		return nil, nil, ErrConflict
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	// 仍有未结任务池时不能再派第二个组。
	open, err := t.Tx.HcmPerTaskPool.Query().Where(pool.ReviewIDIn(ids...), pool.ClosedAtIsNil()).Exist(t.ctx)
	if err != nil || open {
		return nil, nil, ErrConflict
	}
	return rows, ids, nil
}

// availableReviewers 预览和确认都核实当前合格人员，缺人时保持原代及受阻证据。
func (t *approvalTicket) availableReviewers(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) (nameRefreshState, error) {
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
	st, err := in.retryGroup(d, rows)
	if err != nil {
		return st, err
	}
	if st.src == nil || st.set.Digest() == "" {
		return st, ErrConflict
	}
	if data.NameOutcome(st.set.Rows) != "CANDIDATES" {
		return st, nil
	}
	// 复用实际派发的来源判定，不能以有账号代替有全组资格。
	sources, err := DispatchNameReviewers(t.ctx, t.Tx, data.NameDispatch{Docket: d, Set: st.set, At: t.Now})
	if err != nil {
		return st, err
	}
	if len(sources) == 0 {
		return st, ErrNameReviewersMissing
	}
	return st, nil
}
