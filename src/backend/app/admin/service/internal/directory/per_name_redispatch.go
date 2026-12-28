// 无合格核对人挂起的同名组由现任经办正式重查来源后重派，不新增审批步骤。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
)

// redispatchName 只对受阻同名组重派，预览和确认使用同一企业锁和版本。
func (w Workflow) redispatchName(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		rows, err := x.approvalTickets(id)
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
	if !t.redispatchAllowed(q) {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	rows, ids, err := t.blockedGroup(d)
	if err != nil {
		return nil, err
	}
	// 确认凭据绑定原单版本、组代和受阻行集合，不能跨页沿用。
	proof := orgDigest("REDISPATCH", q.CaseId, q.RevisionNo, q.ExpectedVersion, q.Generation, d.ID, d.Version, d.MatchEpoch, ids, t.row.Version)
	if !write {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if q.Proof != proof {
		return nil, ErrConflict
	}
	return t.commitRedispatch(q, d, rows)
}

// redispatchAllowed 只允许本单现任经办按当前版本和代次发起。
func (t *approvalTicket) redispatchAllowed(q *api.PersonnelApprovalAction) bool {
	if t.me == nil || t.owners == nil || q.RevisionNo != fmt.Sprint(t.Value.Number) ||
		q.ExpectedVersion != fmt.Sprint(t.Value.Version) || q.Generation != t.Value.Generation {
		return false
	}
	if t.row.FormKey == "profile" {
		return t.profileRedispatchAllowed()
	}
	return t.row.FormKey == "entry" && t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT")
}

// commitRedispatch 同请求重放回执，首次写入真实命令后重建受阻组。
func (t *approvalTicket) commitRedispatch(q *api.PersonnelApprovalAction, d *ent.HcmPerDocket, rows []*ent.HcmPerReview) (*api.PersonnelApprovalReceipt, error) {
	req := t.request("REDISPATCH", q.RequestId, caseRef(t.record.ID), q)
	req.ActionCode, req.ActorKey = "PER_REDISPATCH", t.personnelActor(t.me.BindingID)
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return t.receipt(), nil
	}
	// 命令和升代重派同事务，失败整笔回滚。
	cmd, err := t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = t.redispatchBlockedNames(d, rows, cmd.ID); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}

// blockedGroup 只接受当前代全为受阻且无未结任务池的同名组。
func (t *approvalTicket) blockedGroup(d *ent.HcmPerDocket) ([]*ent.HcmPerReview, []int64, error) {
	// 当前代只读取受阻行，已处理或失效行不参与重派。
	rows, err := t.Tx.HcmPerReview.Query().Where(hcmperreview.TenantID(d.TenantID), hcmperreview.BookID(d.BookID),
		hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME"), hcmperreview.MatchEpoch(d.MatchEpoch),
		hcmperreview.State("BLOCKED")).Order(hcmperreview.ByID()).All(t.ctx)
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

// redispatchBlockedNames 复用来源适配器重建整组并升代，补上合格人后写入新池。
func (t *approvalTicket) redispatchBlockedNames(d *ent.HcmPerDocket, rows []*ent.HcmPerReview, cmd int64) error {
	if t.row.FormKey == "profile" {
		return t.reissueProfileNames(d, rows, cmd)
	}
	// 入职单仍以原核对来源为准，不能借用更正人的材料。
	store := t.nameStore()
	if store.Keys == nil {
		return ErrConflict
	}
	in := nameRefreshInput{ticket: t, store: store, trigger: &ent.HcmPerPerson{RevisionID: -1}, cmd: cmd, at: t.Now}
	st, err := in.rebuild(d, rows)
	if err != nil {
		return err
	}
	if st.src == nil {
		return ErrConflict
	}
	return in.redispatch(d, st)
}
