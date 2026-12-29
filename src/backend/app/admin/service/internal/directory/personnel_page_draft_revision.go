// 异动和离职页面只改当前未送审修订，受理与原审批共用账号、人员及原单锁。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/encoding/protojson"
)

// pageRevision 当前页面令牌与已加载的服务端审批身份。
type pageRevision struct {
	*approvalTicket                          // 当前原单
	q               *api.PageRevisionRequest // 仅在事务短时持有
	req             flow.Request             // 受理依据
	next            flow.Revision            // 固定流程校验后的状态
}

// PageRevision 锁前只校验目标格式与唯一操作正文。
func (w Workflow) PageRevision(ctx context.Context, q *api.PageRevisionRequest, action string) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(q.GetCaseId())
	if err != nil || fmt.Sprint(id) != q.CaseId || !validRevisionPage(q, action) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	// 复用审批的主库查重和完整依赖锁。
	err = w.runPERAction(ctx, id, true, func(x *workSession) error {
		t, err := x.oneDateApproval(id)
		if err != nil {
			return err
		}
		p := &pageRevision{approvalTicket: t, q: q}
		out, err = p.changePage(action)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// validRevisionPage 删除必须二次确认，保存复用对应申请的完整校验。
func validRevisionPage(q *api.PageRevisionRequest, action string) bool {
	for _, value := range []string{q.RevisionId, q.RevisionNo, q.ExpectedVersion} {
		if _, err := per.RecordID(value); err != nil || value[0] == '0' {
			return false
		}
	}
	// 不允许删除同时修改任何字段。
	if action == "VOID" {
		return q.Content == nil && q.Confirm && validKey(q.RequestId)
	}
	if action != "SAVE" || q.Confirm || q.RequestId != "" {
		return false
	}
	return validMove(q.GetMove()) || validExitIssue(q.GetExit()) || validAssignment(q.GetAssignment()) ||
		validEnd(q.GetAssignmentEnd()) || validRelation(q.GetRelation())
}

// currentPage 只接受直接申请的工作，拒绝借旧来源、替代、改期或恢复去改原单。
func (p *pageRevision) currentPage() error {
	t, b := p.approvalTicket, p.body
	if t.owners == nil || b.Term == nil || !t.currentOwner() || !t.permit(t.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	doc := t.owners.docket
	// 跨域关联的子单仍由原办理入口接管。
	move := doc.Kind == "MOVE" && t.registeredMove()
	exit := doc.Kind == "EXIT" && b.IssuedExit != "" && b.Replacement == nil && b.ExitLink == nil && b.ExitItemsFrom == 0
	if !move && !exit || doc.RootCaseID != t.row.CaseID || doc.RevisionID != t.row.ID {
		return ErrConflict
	}
	if fmt.Sprint(t.row.ID) != p.q.RevisionId || fmt.Sprint(t.row.RevisionNo) != p.q.RevisionNo {
		return ErrConflict
	}
	return nil
}

// changePage 同请求返回原受理版本，新请求先经固定流程验版。
func (p *pageRevision) changePage(action string) (*api.PersonnelApprovalReceipt, error) {
	if err := p.currentPage(); err != nil {
		return nil, err
	}
	req, err := p.pageRequest(action)
	if err != nil {
		return nil, err
	}
	// 旧请求也必须先核对当前原单的办理权限。
	p.req = req
	old, err := p.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return p.replayRevision(old.ResultRef, action)
	}
	return p.applyPage(action)
}

// applyPage 未受理的请求只能修改当前草稿。
func (p *pageRevision) applyPage(action string) (*api.PersonnelApprovalReceipt, error) {
	if err := p.advance(action); err != nil {
		return nil, err
	}
	// 无提交记录的草稿才能作废，旧修订永不改写。
	if action == "VOID" {
		return p.persistPage(nil)
	}
	v, err := p.prepareRevision()
	if err != nil {
		return nil, err
	}
	return p.persistPage(v)
}

// pageRequest 摘要覆盖修订、工作版本、业务意图和请求号，原因与金额不进入审计。
func (p *pageRevision) pageRequest(action string) (flow.Request, error) {
	raw, err := protojson.Marshal(p.q)
	if err != nil {
		return flow.Request{}, err
	}
	defer clear(raw)
	key := p.q.RequestId
	if action == "SAVE" {
		key = p.editInput().GetRequestId()
	}
	req := p.request("PAGE", key, caseRef(p.row.CaseID), nil)
	req.ActionCode, req.ActorKey = "PER_REVISION_"+action, p.personnelActor(p.me.BindingID)
	req.Digest, err = perstore.MoveDigest(p.ctx, int64(p.Actor.TenantID), raw)
	return req, err
}

// editInput 所有可改内容共用原申请的请求号和工作定位。
func (p *pageRevision) editInput() moveInput {
	switch v := p.q.Content.(type) {
	case *api.PageRevisionRequest_Move:
		return v.Move
	case *api.PageRevisionRequest_Relation:
		return v.Relation
	case *api.PageRevisionRequest_Assignment:
		return v.Assignment
	case *api.PageRevisionRequest_AssignmentEnd:
		return v.AssignmentEnd
	default:
		return p.q.GetExit()
	}
}

// advance 新稿本人、版本与未提交状态必须同时满足。
func (p *pageRevision) advance(action string) error {
	row := p.row
	if row.ApprovalState != "DRAFT" || row.SubmittedAt != nil || row.FlowRuleID != nil || row.AcceptNo != nil || p.owners.docket.Stage != "SUBMIT" {
		return ErrConflict
	}
	if fmt.Sprint(row.Version) != p.q.ExpectedVersion {
		return ErrConflict
	}
	// 不创建任何审批节点，提交仍由原审批处理器从第一步发起。
	next, err := flow.Decide(p.Value, flow.Decision{Action: action, Actor: workActor(p.me), Authorized: true, Number: row.RevisionNo, ExpectedVersion: row.Version})
	p.next = next
	return entryEditError(err)
}

// replayRevision 只回传原写操作的无敏感定位，不能用重放额外读取正文。
func (p *pageRevision) replayRevision(version, action string) (*api.PersonnelApprovalReceipt, error) {
	state := "DRAFT"
	if action == "VOID" {
		state = "VOID"
	}
	return &api.PersonnelApprovalReceipt{CaseId: p.q.CaseId, RevisionId: p.q.RevisionId, RevisionNo: p.q.RevisionNo, Version: version, State: state}, nil
}
