// 受阻核对独立处置：预览、确认和只读原号回查均在原单权限内。
package directory

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// validReviewAction 只读原号不接收载荷，提交必须签发同一页的预览。
func validReviewAction(q *api.PersonnelApprovalAction, write bool) bool {
	expected := &api.PersonnelApprovalAction{Action: q.Action, CaseId: q.CaseId, RequestId: q.RequestId, ResultOnly: q.ResultOnly}
	if q.ResultOnly {
		return !write && validKey(q.RequestId) && proto.Equal(q, expected)
	}
	expected.Generation, expected.ExpectedVersion, expected.RevisionNo = q.Generation, q.ExpectedVersion, q.RevisionNo
	expected.Reason, expected.Proof = q.Reason, q.Proof
	if !orgText(q.Reason) || q.Generation < 1 || !compareVersion(q.RevisionNo) || !compareVersion(q.ExpectedVersion) || !proto.Equal(expected, q) {
		return false
	}
	if write {
		return validKey(q.RequestId) && q.Proof != ""
	}
	return q.RequestId == "" && q.Proof == ""
}

// resolveReview 不使用审批通过或核对通过分支。
func (w Workflow) resolveReview(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if !validReviewAction(q, write) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		var e error
		out, e = x.resolveGroup(w, id, q, write)
		return e
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// resolveGroup 先按本人受理键定位，再按原组和现权限核验。
func (x *workSession) resolveGroup(w Workflow, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if x.me == nil || x.blockedMenu() == nil {
		return nil, ErrForbidden
	}
	req := x.request(q.Action, q.RequestId, caseRef(id), q)
	req.ActionCode, req.ActorKey = "PER_"+q.Action, x.personnelActor(x.me.BindingID)
	prior, err := x.reviewRef(req, q.ResultOnly, write)
	if err != nil {
		return nil, err
	}
	// 尚未登记的原号只能查空，不能进入执行路径。
	g, err := x.locateReview(id, reviewActionKind(q.Action), prior)
	if err != nil {
		return nil, err
	}
	return g.processReview(w, req, q, prior > 0)
}

// reviewRef 核对处置始终绑定原任务，不能借原号查询换代后的其他任务。
func (x *workSession) reviewRef(req flow.Request, only, write bool) (int64, error) {
	old, err := x.reviewPrior(req, only, write)
	if err != nil || old == nil {
		return 0, err
	}
	id, err := strconv.ParseInt(old.ResultRef, 10, 64)
	if err != nil || id <= 0 || old.Outcome != "COMPLETED" {
		return 0, ErrConflict
	}
	return id, nil
}

// reviewPrior 重试校验原载荷，原号只查本人对应动作与原单。
func (x *workSession) reviewPrior(req flow.Request, only, write bool) (*ent.HcmCommand, error) {
	if write {
		return x.prior(req)
	}
	if !only {
		return nil, nil
	}
	old, err := x.priorRow(req)
	if ent.IsNotFound(err) || err == nil && old.ObjectKey != req.ObjectKey {
		return nil, nil
	}
	return old, err
}

// processReview 本次处置不能以核对人或原经办权限替代。
func (g *reviewSet) processReview(w Workflow, req flow.Request, q *api.PersonnelApprovalAction, found bool) (*api.PersonnelApprovalReceipt, error) {
	op, state := "recover", "REASSIGNED"
	if strings.HasPrefix(q.Action, "RETURN_") {
		op, state = "exception_return", "RETURNED"
	}
	if !g.resolvePermit(op) {
		return nil, ErrForbidden
	}
	if found {
		return g.reviewReceipt(q, state), nil
	}
	if q.ResultOnly {
		return nil, roles.ErrNotFound
	}
	return g.reviewChange(w, req, q, state)
}

// reviewChange 只在当前代发起真实核对动作。
func (g *reviewSet) reviewChange(w Workflow, req flow.Request, q *api.PersonnelApprovalAction, state string) (*api.PersonnelApprovalReceipt, error) {
	if !g.matches(q.RevisionNo, q.ExpectedVersion, q.Generation) {
		return nil, ErrConflict
	}
	p, err := g.plan(w)
	if err != nil {
		return nil, err
	}
	// 最终授权和当前人数同时约束动作。
	if !slices.Contains(p.actions(), q.Action) {
		return nil, ErrConflict
	}
	return p.confirmReview(req, q, state)
}

// reviewReceipt 只交付本动作原始结果，禁止携带原件或处置说明。
func (g *reviewSet) reviewReceipt(q *api.PersonnelApprovalAction, state string) *api.PersonnelApprovalReceipt {
	return &api.PersonnelApprovalReceipt{CaseId: q.CaseId, State: state, ResultAction: &q.Action, RevisionId: fmt.Sprint(g.row.ID), RevisionNo: fmt.Sprint(g.row.RevisionNo)}
}

// confirmReview 当前人员、组、版本、代次、理由及原来源均进入一次预览。
func (p *reviewPlan) confirmReview(req flow.Request, q *api.PersonnelApprovalAction, state string) (*api.PersonnelApprovalReceipt, error) {
	proof := orgDigest(req.ActorKey, p.Guard, q.Action, q.Reason, q.CaseId, q.ExpectedVersion, q.RevisionNo, q.Generation, p.row.ID, nameReviewIDs(p.rows), p.basis, p.ids)
	out := p.reviewReceipt(q, state)
	if q.Proof == "" {
		out.Proof = proof
		out.ResultAction = nil
		return out, nil
	}
	if proof != q.Proof {
		return nil, ErrConflict
	}
	// 受理、密封说明、旧池关闭和新待办同成败。
	cmd, err := p.workSession.record(req, fmt.Sprint(p.rows[0].ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = p.saveReview(cmd, q, state); err != nil {
		return nil, err
	}
	return out, nil
}

// saveReview 处置事件与核对结论分开，永不代签查验。
func (p *reviewPlan) saveReview(cmd *ent.HcmCommand, q *api.PersonnelApprovalAction, state string) error {
	reason, err := perstore.RecordReason(p.ctx, p.Tx, cmd, q.Reason)
	if err != nil {
		return err
	}
	code := "REASSIGNED"
	if state == "RETURNED" {
		code = "NO_REVIEWER"
		err = p.returnReview(reason)
	} else {
		err = p.apply(cmd.ID)
	}
	if err != nil {
		return err
	}
	// 审计只留说明摘要。
	_, err = p.log(cmd, cmd.ObjectKey, workLog{Revision: p.row.RevisionNo, Reason: code, ReasonDigest: orgDigest(q.Reason), Receipt: state})
	return err
}
