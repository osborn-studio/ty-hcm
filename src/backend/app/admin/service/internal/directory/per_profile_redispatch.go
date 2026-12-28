// 同名姓名更正只在本稿重派核对任务。预览和确认都不允许无来源重新生成受阻组。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// answerProfileRedispatch 原经办资格、审批版本及全部当前候选必须能重新核实。
func (t *approvalTicket) answerProfileRedispatch(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if t.me == nil || t.owners == nil || q.RevisionNo != fmt.Sprint(t.Value.Number) || q.ExpectedVersion != fmt.Sprint(t.Value.Version) || q.Generation != t.Value.Generation || !t.profileRedispatchAllowed() {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	rows, ids, err := t.blockedGroup(d)
	if err != nil {
		return nil, err
	}
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
	digest, err := in.profileRetryDigest(d, rows)
	if err != nil {
		return nil, err
	}
	// 原单、核对组和依据变化后不能复用旧预览。
	proof := orgDigest("REDISPATCH", q.CaseId, q.RevisionNo, q.ExpectedVersion, q.Generation, d.ID, d.Version, d.MatchEpoch, ids, t.row.Version, digest)
	return in.confirmProfileRetry(q, rows, proof, write)
}

// profileRetryDigest 只允许整组仍受阻的本稿重派，补人前不签预览，不覆盖已有结论。
func (in nameRefreshInput) profileRetryDigest(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) (string, error) {
	st, err := in.profileNameGroup(d)
	if err != nil {
		return "", err
	}
	if len(st.rows) != len(rows) || st.set.Digest() == "" {
		return "", ErrConflict
	}
	// 已没有同名候选的稿也允许刷新为空组证据。
	if len(st.set.Rows) > 0 {
		t := in.ticket
		sources, err := DispatchNameReviewers(t.ctx, t.Tx, data.NameDispatch{Docket: d, Set: st.set, At: in.at})
		if err != nil {
			return "", err
		}
		if len(sources) == 0 {
			return "", ErrConflict
		}
	}
	return st.set.Digest(), nil
}

// confirmProfileRetry 预览不落库，真实命令和重派同一事务提交，不推进审批。
func (in nameRefreshInput) confirmProfileRetry(q *api.PersonnelApprovalAction, rows []*ent.HcmPerReview, proof string, write bool) (*api.PersonnelApprovalReceipt, error) {
	t := in.ticket
	if !write {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if q.Proof != proof {
		return nil, ErrConflict
	}
	// 写命令前按当前经办身份查询相同请求。
	req := t.request("REDISPATCH", q.RequestId, caseRef(t.record.ID), q)
	req.ActionCode, req.ActorKey = "PER_REDISPATCH", t.personnelActor(t.me.BindingID)
	old, err := t.prior(req)
	if err != nil || old != nil {
		return t.receipt(), err
	}
	// 确认时再次派发真实来源，保留前代核对记录。
	cmd, err := t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	return t.receipt(), in.replaceProfileNames(t.owners.docket, rows, cmd.ID)
}
