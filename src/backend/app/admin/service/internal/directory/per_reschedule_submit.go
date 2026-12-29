// 改期子单与送审在同一命令事务内完成，重试只读原受理。
package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
)

// SubmitReschedule 先判定的回调不写入，PLAN/ACTUAL 才创建并送审子单。
func (w Workflow) SubmitReschedule(ctx context.Context, in *api.RescheduleSubmitRequest, decide func(*RescheduleWork, string) *api.ReschedulePreviewReply) (*api.RescheduleSubmitReply, error) {
	id, err := rescheduleTarget(in.GetCaseId(), in.GetRevisionId(), in.GetDay(), in.GetRequestId())
	if err != nil || decide == nil {
		return nil, ErrInvalid
	}
	var out *api.RescheduleSubmitReply
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, true, func(x *workSession) error {
		out, err = x.submitDateChild(id, in, decide)
		return err
	})
	// 受阻尝试和原执行已经提交，再向本次送审返回冲突。
	if err == nil && out == nil {
		return nil, ErrConflict
	}
	return out, err
}

// dateAccept 一次改期受理的请求、命令跟踪和内容摘要。
type dateAccept struct {
	in  *api.RescheduleSubmitRequest // 本次提交参数
	req flow.Request                 // 受理命令跟踪
	key string                       // 新日期与原因摘要
}

// submitDateChild 重试先回原结果，首次受理才创建子单。
func (x *workSession) submitDateChild(id int64, in *api.RescheduleSubmitRequest, decide func(*RescheduleWork, string) *api.ReschedulePreviewReply) (*api.RescheduleSubmitReply, error) {
	t, err := x.approvalTickets(id)
	if err != nil || len(t) != 1 || t[0].owners == nil || fmt.Sprint(t[0].row.ID) != in.GetRevisionId() || !t[0].canReadDate() {
		return nil, ErrConflict
	}
	// 同一请求号先回查原受理，未知状态不能当作首次提交。
	key := dateIntent(t[0].row.ID, in)
	req := dateRequest(t[0], in, key)
	old, err := t[0].prior(req)
	if err != nil || old != nil {
		return x.dateChildResult(t[0].owners.docket, old, err)
	}
	w, err := x.rescheduleWork(id, in.GetRevisionId(), in.GetDay())
	if err != nil {
		return nil, err
	}
	if err = w.proposeTrial(in.ProbationEnd, in.Day); err != nil {
		return nil, err
	}
	return x.submitDateResult(t[0], w, dateAccept{in: in, req: req, key: key}, decide(w, in.GetDay()))
}

// submitDateResult 已核实的实际日锁单独留证，普通拒绝不写受理。
func (x *workSession) submitDateResult(t *approvalTicket, w *RescheduleWork, a dateAccept, preview *api.ReschedulePreviewReply) (*api.RescheduleSubmitReply, error) {
	if preview.GetAction() == "BLOCKED" && len(preview.GetBlocks()) > 0 {
		return nil, x.rejectLockedDate(t, w)
	}
	// 只有判定层给出可办理结论才建子单送审。
	if preview.GetAction() != "PLAN" && preview.GetAction() != "ACTUAL" {
		return nil, ErrConflict
	}
	return x.acceptDateChild(t, w, a)
}

// dateRequest 请求号绑定原批准、新日期、原因和本次提交人。
func dateRequest(t *approvalTicket, in *api.RescheduleSubmitRequest, key string) flow.Request {
	d := t.owners.docket
	actor := workActor(t.me)
	return flow.Request{TenantID: uint32(d.TenantID), BookID: d.BookID, ActorKey: t.personnelActor(actor.BindingID),
		ActionCode: "PER_RESCHEDULE", ObjectKey: caseRef(d.CaseID), RequestKey: in.GetRequestId(),
		Digest: orgDigest(key, actor)}
}

// acceptDateChild 命令先作为 HANDLER 依据，后续审批复用同一受理号。
func (x *workSession) acceptDateChild(t *approvalTicket, w *RescheduleWork, a dateAccept) (*api.RescheduleSubmitReply, error) {
	cmd, err := x.record(a.req, a.key, "COMPLETED")
	if err != nil {
		return nil, err
	}
	// 子单、修订和办理稿同事务建立后才能送审。
	child, err := x.createDateChild(t, w, a.in.GetDay(), cmd.ID)
	if err != nil {
		return nil, err
	}
	// 送审失败时子单随调用方事务整体回滚，不留空单。
	receipt, err := child.submitDate(a.req)
	if err != nil {
		return nil, err
	}
	return x.finishDateAccept(w, child, receipt)
}

// finishDateAccept 送审成功后推进原单日期阶段并投影受理回执。
func (x *workSession) finishDateAccept(w *RescheduleWork, child *approvalTicket, receipt *api.PersonnelApprovalReceipt) (*api.RescheduleSubmitReply, error) {
	scope := data.RescheduleScope{Tenant: w.Root.Doc.TenantID, Book: w.Root.Doc.BookID, Case: w.Root.Doc.CaseID}
	// 原单进入日期审批在途，旧阶段页不能覆盖。
	change := data.DateStageChange{From: w.Root.Doc.Stage, To: data.DateApproving}
	if _, err := data.SetDateStage(x.ctx, x.Tx, scope, change); err != nil {
		return nil, err
	}
	return &api.RescheduleSubmitReply{CaseId: fmt.Sprint(child.record.ID), RevisionId: fmt.Sprint(child.row.ID), State: receipt.State}, nil
}

// createDateChild 独立 case、修订和 ENTRY_DATE 办理稿同事务建立。
func (x *workSession) createDateChild(t *approvalTicket, w *RescheduleWork, day string, command int64) (*approvalTicket, error) {
	c, err := x.createDateCase(w)
	if err != nil {
		return nil, err
	}
	// 原批准载荷复制到子修订并生成办理稿。
	_, doc, err := x.createDateRevision(t, w, c, day)
	if err != nil {
		return nil, err
	}
	// 首次办理人作为 HANDLER 参与挂到本次受理命令。
	participant := perstore.DocketParticipant{Docket: doc, CommandID: command, Actor: w.Actor, Role: "HANDLER"}
	if err = participant.Add(x.ctx, x.Tx); err != nil {
		return nil, err
	}
	rows, err := x.approvalTickets(c.ID)
	if err != nil || len(rows) != 1 {
		return nil, ErrConflict
	}
	return rows[0], nil
}

// createDateCase 改期是独立关联单，不覆盖原单号或对象键。
func (x *workSession) createDateCase(w *RescheduleWork) (*ent.HcmCase, error) {
	root := w.Root.Doc
	return x.Tx.HcmCase.Create().SetTenantID(root.TenantID).SetBookID(root.BookID).SetBusinessCode("PER").
		SetCompanyKey(root.CompanyKey).SetObjectKey(rand.Text()).Save(x.ctx)
}

// createDateRevision 子修订和办理稿都指向本次新建的原单，不沿用原执行。
func (x *workSession) createDateRevision(t *approvalTicket, w *RescheduleWork, c *ent.HcmCase, day string) (*ent.HcmRevision, *ent.HcmPerDocket, error) {
	payload, form, err := datePayload(t, w, c.ID, day)
	if err != nil {
		return nil, nil, err
	}
	rev, err := x.Tx.HcmRevision.Create().SetTenantID(c.TenantID).SetBookID(c.BookID).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(int64(w.Actor.MemberID)).SetOwnerBindingID(w.Actor.BindingID).SetSubjectKey(t.body.Store).
		SetFormKey("entry").SetFormVersion("1").SetPayload(payload).SetApprovalState("DRAFT").Save(x.ctx)
	if err != nil {
		return nil, nil, err
	}
	doc, err := x.createDateDocket(w, rev, form, day)
	return rev, doc, err
}

// datePayload 原批准内容只读复制，改期单不沿用原执行、审批或发号状态。
func datePayload(t *approvalTicket, w *RescheduleWork, caseID int64, day string) ([]byte, []byte, error) {
	body := t.body.entryPayload
	// 子单只保留本次新日期段，不继承原发号和占用键。
	body.Issued, body.DateTrial, body.PriorTrial = nil, w.ProbationEnd, w.priorTrial
	if w.Fact != nil && w.Inspection != nil {
		body.DateVisit = &dateVisit{Fact: w.Fact.ID, Inspection: w.Inspection.ID, Signer: w.Actor, ActorKey: t.personnelActor(w.Actor.BindingID)}
	}
	body.Owner = w.Actor.PersonKey
	body.Segment = fmt.Sprintf("ENTRY_DATE-%d", caseID)
	values := proto.Clone(t.body.Data).(*api.PersonnelDraftData)
	values.ArrivalDate, values.OccupancyKey = &day, &body.Segment
	body.Data = values
	// 原批准载荷原样复制，仅改期字段不同。
	raw, err := json.Marshal(approvalPayload{entryPayload: body, SourceSystem: t.body.SourceSystem})
	if err != nil {
		return nil, nil, err
	}
	// 办理稿只保留原快照，不沿用原修订号。
	form, err := dateForm(w.Root.Doc.Form)
	if err != nil {
		return nil, nil, err
	}
	formRaw, err := json.Marshal(form)
	return raw, formRaw, err
}

// dateForm 只从原批准快照恢复办理稿，解析失败不猜内容。
func dateForm(raw []byte) (data.FormContent, error) {
	var form data.FormContent
	if json.Unmarshal(raw, &form) != nil {
		return form, ErrConflict
	}
	form.Revision = 0
	return form, nil
}

// createDateDocket 子单指向原已批修订，生效日只来自本次请求。
func (x *workSession) createDateDocket(w *RescheduleWork, rev *ent.HcmRevision, form []byte, day string) (*ent.HcmPerDocket, error) {
	root := w.Root
	effective, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, ErrInvalid
	}
	doc := x.Tx.HcmPerDocket.Create().SetTenantID(rev.TenantID).SetBookID(rev.BookID).SetCaseID(rev.CaseID).
		SetRootCaseID(root.Doc.CaseID).SetParentRevisionID(root.Rev.ID).SetRevisionID(rev.ID).SetKind("ENTRY_DATE").
		SetSubjectKey(root.Doc.SubjectKey).SetCompanyKey(root.Doc.CompanyKey).SetOrgID(root.Doc.OrgID).
		SetOwnerMember(int64(w.Actor.MemberID)).SetOwnerBindingID(w.Actor.BindingID).SetEffectiveOn(effective).
		SetStage("VERIFY").SetFillMode(root.Doc.FillMode).SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest(orgDigest(root.Rev.ID, day, root.Doc.Version+1, root.Instr.ID)).SetForm(form)
	return doc.Save(x.ctx)
}

// submitDate 同一 newApproval 先产出服务端 proof，再在调用方事务内确认。
func (t *approvalTicket) submitDate(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	if err := t.selectRule(); err != nil {
		return nil, err
	}
	// 子单以本次提交人送审，沿用原单受理号和跟踪。
	q := &api.PersonnelApprovalAction{Action: "SUBMIT", CaseId: fmt.Sprint(t.record.ID), RevisionNo: "1", ExpectedVersion: "1", RequestId: req.RequestKey}
	approvalReq, err := t.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	approvalReq.ActionCode, approvalReq.ObjectKey, approvalReq.Digest = req.ActionCode, req.ObjectKey, req.Digest
	// 先在只读预览取得本次 proof，再在同一事务确认。
	preview, err := t.newApproval(q, approvalReq, false)
	if err != nil {
		return nil, err
	}
	q.Proof = preview.Proof
	return t.newApproval(q, approvalReq, true)
}

// dateChildResult 同一请求重放只回读关联单，不重新判定当前新日期。
func (x *workSession) dateChildResult(d *ent.HcmPerDocket, old *ent.HcmCommand, prior error) (*api.RescheduleSubmitReply, error) {
	if prior != nil || old == nil {
		return nil, ErrConflict
	}
	scope := data.RescheduleScope{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID}
	rev, err := x.dateRevision(scope, old)
	if err != nil {
		return nil, err
	}
	return &api.RescheduleSubmitReply{CaseId: fmt.Sprint(rev.CaseID), RevisionId: fmt.Sprint(rev.ID), State: rev.ApprovalState}, nil
}
