// 发单后、审批前的入职取消。审批修订仍是未提交稿，办理登记和解占时间共同证明终态。
package directory

import (
	"context"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// cancelIssuedEntry 与送审共用账号发现、企业锁、原单锁以及提交未明回查。
func (w Workflow) cancelIssuedEntry(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	reason, ok := per.ProfileText(q.Reason, 500)
	if !ok || q.ExpectedVersion == "" || q.RevisionNo == "" || q.Generation < 0 || !cancelRequest(q, write) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	// 锁内重新装载经办与门店权限，预览不登记命令。
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		t, err := x.oneDateApproval(id)
		if err != nil {
			return err
		}
		out, err = t.entryCancellation(q, reason, write)
		return err
	})
	return out, err
}

// cancelRequest 预览不能自带签署，提交同时要求凭据和幂等键。
func cancelRequest(q *api.PersonnelApprovalAction, write bool) bool {
	if write {
		return validKey(q.RequestId) && len(q.Proof) == 64
	}
	return q.RequestId == "" && q.Proof == ""
}

// entryCancellation 回查也要复核当前权限，不向独立审批人或其他经办暴露办理回执。
func (t *approvalTicket) entryCancellation(q *api.PersonnelApprovalAction, reason string, write bool) (*api.PersonnelApprovalReceipt, error) {
	if err := t.checkCancellationOwner(); err != nil {
		return nil, err
	}
	d := t.owners.docket
	req := t.request(q.Action, q.RequestId, caseRef(d.CaseID), q)
	req.ActorKey, req.ActionCode = t.personnelActor(t.me.BindingID), "PER_CANCEL"
	// 只在原请求成功且仍是取消终态时返回原回执。
	if write {
		old, err := t.prior(req)
		if err != nil {
			return nil, err
		}
		if old != nil {
			if d.Stage != "CANCELLED" {
				return nil, ErrConflict
			}
			return t.cancelReceipt(d.Version), nil
		}
	}
	return t.confirmEntryCancellation(q, reason, req)
}

// checkCancellationOwner 只允许经办本人处理其负责店铺的他人入职。
func (t *approvalTicket) checkCancellationOwner() error {
	if t.owners == nil || t.row.FormKey != "entry" || !t.currentOwner() || !t.permit(t.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	d := t.owners.docket
	if !t.matchesDocket(d) || d.Kind != "ENTRY" || d.RootCaseID != d.CaseID || t.entryStore(t.body.Object) != t.body.Store {
		return ErrConflict
	}
	// 自己的入职不得借兼任经办权限办理。
	if followupSamePerson(t.me.Person, d.SubjectKey, t.aliases) {
		return ErrForbidden
	}
	return nil
}

// confirmEntryCancellation 即使审批版本没变，员工填写、接手或退补后也不能沿用旧预览。
func (t *approvalTicket) confirmEntryCancellation(q *api.PersonnelApprovalAction, reason string, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	d, r := t.owners.docket, t.row
	if r.ApprovalState != "DRAFT" || q.Generation != 0 || q.RevisionNo != fmt.Sprint(r.RevisionNo) || q.ExpectedVersion != fmt.Sprint(r.Version) {
		return nil, ErrConflict
	}
	if !slices.Contains([]string{"FILL", "SUPPLEMENT", "VERIFY", "RETURNED"}, d.Stage) {
		return nil, ErrConflict
	}
	// 绑定旧单、旧修订、当前经办、办理版本和本次原因。
	proof := orgDigest(req.ActionCode, req.ActorKey, r.ID, r.Version, d.ID, d.Version, d.OwnerEpoch, d.FillEpoch, d.Stage, reason)
	out := t.cancelReceipt(d.Version + 1)
	if q.Proof == "" {
		out.Proof = proof
		return out, nil
	}
	if q.Proof != proof {
		return nil, ErrConflict
	}
	return out, t.saveEntryCancellation(req, reason, proof)
}

// cancelReceipt 版本为办理登记结束版，可用于按原内容重新填写。
func (t *approvalTicket) cancelReceipt(version int64) *api.PersonnelApprovalReceipt {
	return &api.PersonnelApprovalReceipt{CaseId: fmt.Sprint(t.row.CaseID), RevisionId: fmt.Sprint(t.row.ID), RevisionNo: fmt.Sprint(t.row.RevisionNo), Version: fmt.Sprint(version), State: "CANCELLED"}
}

// saveEntryCancellation 原因密封、状态和回收任务与同一受理记录共同提交。
func (t *approvalTicket) saveEntryCancellation(req flow.Request, reason, proof string) error {
	d := t.owners.docket
	cmd, err := t.approvalCommandRow(req)
	if err != nil {
		return err
	}
	if _, err = perstore.RecordReason(t.ctx, t.Tx, cmd, reason); err != nil {
		return err
	}
	// 锁定原单当代的预留和同名来源，失败整笔回滚。
	if err = t.releaseEntryDraft(d, proof); err != nil {
		return err
	}
	if err = t.closeCancelledEntry(d, cmd); err != nil {
		return err
	}
	_, err = t.log(cmd, req.ObjectKey, workLog{Revision: t.row.RevisionNo, Before: d.Version, After: d.Version + 1, Receipt: "CANCELLED", ReasonDigest: proof})
	return err
}

// releaseEntryDraft 不动历次退审已释放的预留，原单互斥的关闭时间是资料计期依据。
func (t *approvalTicket) releaseEntryDraft(d *ent.HcmPerDocket, proof string) error {
	if err := t.releaseHeld("CANCEL", proof); err != nil {
		return err
	}
	in := nameRefreshInput{ticket: t, at: t.Now}
	rows, err := in.active(d)
	if err != nil {
		return err
	}
	if err = in.expire(d, rows); err != nil {
		return err
	}
	// 只允许关闭本修订仍持有的在办。
	n, err := t.closeDocketExclusions(d)
	if err == nil && n == 0 {
		return ErrConflict
	}
	return err
}
