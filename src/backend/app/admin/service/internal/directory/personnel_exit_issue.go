// 离职建稿与办理登记同事务完成，不接收客户端指定的批准、状态、操作者或原指令。
package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// IssueExit 预查只取工作关联键，实际工作、门店和权限均在人员锁内核实。
func (w Workflow) IssueExit(ctx context.Context, in *api.PersonnelExitIssue) (*api.PersonnelApprovalReceipt, error) {
	if !validExitIssue(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), true, func(x *workSession) error {
		t, err := x.exitDraft(in)
		if err != nil {
			return err
		}
		// 命令与本次账号、工作和版本绑定。
		out, err = t.requestExitIssue(in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// validExitIssue 只收公历末日、精确版本、既定原因和本次实际填写的说明。
func validExitIssue(in *api.PersonnelExitIssue) bool {
	if in == nil || !validKey(in.RequestId) || !per.TermReference(in.EmploymentNo) || !orgText(in.Explanation) || len(in.Handovers) > 493 {
		return false
	}
	v, err := per.RecordID(in.ExpectedVersion)
	if err != nil || fmt.Sprint(v) != in.ExpectedVersion {
		return false
	}
	switch in.Reason {
	case "PERSONAL", "CONTRACT_END", "INTERNSHIP_END", "DISMISSAL", "OTHER":
		return true
	}
	return false
}

// exitDraft 先核主店发起资格，不暴露其他人的工作是否存在。
func (x *workSession) exitDraft(in *api.PersonnelExitIssue) (*approvalTicket, error) {
	span, err := per.BusinessPeriod(in.LastDay, in.LastDay)
	if err != nil {
		return nil, ErrInvalid
	}
	store := x.entryStore(in.ObjectId)
	if x.me == nil || store == "" {
		return nil, ErrForbidden
	}
	// 核算公司待锁内取得工作后补齐。
	p := &perstore.TermProof{Book: fmt.Sprint(x.Actor.BookID), Job: in.EmploymentNo, Day: span.Until, Last: in.LastDay, Store: store, Axis: "EXIT", Value: in.Reason, Service: "PER_EXIT", Authority: "LOCAL", Owner: x.me.Person}
	t := &approvalTicket{ticket: &ticket{workSession: x}}
	t.body.entryPayload = entryPayload{Owner: x.me.Person, Store: store, Object: in.ObjectId, Key: rand.Text(), Version: in.ExpectedVersion, Term: p, Data: &api.PersonnelDraftData{ArrivalDate: &p.Day}}
	if !t.permit(x.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	return t, nil
}

// requestExitIssue 受理摘要使用本企业说明用途，明文不写日志或受理表。
func (t *approvalTicket) requestExitIssue(in *api.PersonnelExitIssue) (*api.PersonnelApprovalReceipt, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	req := t.request("EXIT_ISSUE", in.RequestId, "exit:"+orgDigest(in.EmploymentNo), nil)
	req.ActionCode, req.ActorKey = "PER_EXIT_ISSUE", t.personnelActor(t.me.BindingID)
	req.Digest, err = perstore.MoveDigest(t.ctx, int64(t.Actor.TenantID), raw)
	if err != nil {
		return nil, err
	}
	// 原号重试不创建工作事项或重发命令。
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return t.issuedExitReceipt(old)
	}
	t.body.IssuedExit = req.Digest
	return t.issueDraft(req, in)
}

// issuedExitReceipt 历史受理仍需本人持有当下工作范围和办理权。
func (t *approvalTicket) issuedExitReceipt(cmd *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(cmd.ResultRef)
	if err != nil {
		return nil, ErrConflict
	}
	rows, err := t.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].body.IssuedExit != cmd.RequestDigest || rows[0].owners == nil || !rows[0].currentOwner() || !rows[0].permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	return rows[0].receipt(), nil
}

// issueDraft 首修订生成后仍在原事务内，登记、密封或审计失败时整笔回滚。
func (t *approvalTicket) issueDraft(req flow.Request, in *api.PersonnelExitIssue) (*api.PersonnelApprovalReceipt, error) {
	change, err := t.preparePageExit(in)
	if err != nil {
		return nil, err
	}
	// 只有核准的实际工作才能成为首修订。
	t.bindChange(change)
	if err = t.createTermDraft(nil); err != nil {
		return nil, err
	}
	if !t.decode() {
		return nil, ErrConflict
	}
	return change.recordExitIssue(req, in)
}

// preparePageExit 与改稿共用来源清点、工作版本和交接核验。
func (t *approvalTicket) preparePageExit(in *api.PersonnelExitIssue) (*termChange, error) {
	// 既有命令照常回读，新离职只接受已完成授权来源清点的企业。
	if err := requireExitInventory(t.ctx, t.Tx, int64(t.Actor.TenantID)); err != nil {
		return nil, err
	}
	if err := t.issueWork(in); err != nil {
		return nil, err
	}
	return t.loadTerm()
}
