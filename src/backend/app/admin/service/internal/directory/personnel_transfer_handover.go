// 单店暂存仅能由覆盖两侧的有效经办人按原号承接。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// takeTransfer 先核对当前人员身份、暂存原件和双方资格。
func (t *approvalTicket) takeTransfer(in *api.PersonnelTransferRequest) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(in.DraftCaseId)
	if err != nil || fmt.Sprint(id) != in.DraftCaseId {
		return nil, ErrInvalid
	}
	rows, err := t.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || !rows[0].mayTake(in) {
		return nil, ErrForbidden
	}
	// 请求绑定当前接手人，原草稿经办人不能借此重放。
	v := rows[0]
	req := t.request("PER_TRANSFER_TAKE", in.RequestId, caseRef(id), in)
	req.ActorKey = fmt.Sprintf("u:%d:m:%d:b:%d", t.Actor.UserID, t.Actor.MembershipID, t.me.BindingID)
	return v.takeRequest(req)
}

// mayTake 禁止拿另一条来源、不同日期或单店资格试探已存单据。
func (t *approvalTicket) mayTake(in *api.PersonnelTransferRequest) bool {
	p := t.body
	return t.row.FormKey == "transfer" && p.Term != nil && p.Term.Target != nil && p.Key == in.SourceKey && p.Version == in.SourceVersion &&
		p.Object == in.ObjectId && p.Term.Day == in.EffectiveOn && t.permit(t.me, "entry", "submit", "DRAFT")
}

// takeRequest 重放只读当前经办人仍获权的原单。
func (t *approvalTicket) takeRequest(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return t.termReplay(old.ResultRef)
	}
	if t.Value.State != "DRAFT" || !t.body.Handover {
		return nil, ErrConflict
	}
	return t.acceptHandover(req)
}

// acceptHandover 接手前再次查证原资料。
func (t *approvalTicket) acceptHandover(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	v, err := t.loadTerm()
	if err != nil {
		return nil, err
	}
	if v.digest != t.body.Digest {
		return nil, ErrConflict
	}
	if err = t.takeRevision(); err != nil {
		return nil, err
	}
	return t.recordTerm(req)
}

// takeRevision 旧草稿只作留痕，按独立的新绑定另立修订，尚未进入审批。
func (t *approvalTicket) takeRevision() error {
	row := t.row
	err := t.Tx.HcmRevision.UpdateOne(row).Where(hcmrevision.Version(row.Version), hcmrevision.ApprovalState("DRAFT")).
		SetApprovalState("VOID").SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
	if err != nil {
		return err
	}
	t.Value = flow.Revision{Number: row.RevisionNo + 1, Version: 1, State: "DRAFT", Owner: workActor(t.me)}
	if err = t.bumpCase(); err != nil {
		return err
	}
	// 不携带原人员的经办资格。
	t.body.Owner, t.body.Handover = t.me.Person, false
	return t.createRevision(row, t.body.entryPayload, false)
}
