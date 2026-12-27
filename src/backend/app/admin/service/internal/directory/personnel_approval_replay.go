// 单人指派按原命令的事件区分同代接收与终审。候选池仍按保存的办理凭据回查。
package directory

import (
	"encoding/json"
	"fmt"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// oldDecisionActor 只在原绑定已经办过本代时定位受理主体。原请求号和摘要必须同时相符。
func (t *approvalTicket) oldDecisionActor(q *api.PersonnelApprovalAction, key string) (string, error) {
	if q.RequestId == "" {
		return "", nil
	}
	for _, task := range t.tasks {
		if task.Generation != q.Generation || valueOf(task.HandledBy) != int64(t.Actor.UserID) || valueOf(task.AssigneeBindingID) != t.me.BindingID {
			continue
		}
		// 同一实办人的各份委托都有独立命令域。存量 WF_PER 命令只含实办人绑定。
		return t.findDecisionActor(q, key)
	}
	return "", nil
}

// findDecisionActor 只定位原受理键，受理重放仍由 prior 完整核对对象、摘要和主库结果。
func (t *approvalTicket) findDecisionActor(q *api.PersonnelApprovalAction, key string) (string, error) {
	c, err := t.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(t.row.TenantID), hcmcommand.BookID(t.row.BookID),
		hcmcommand.RequestKey(q.RequestId), hcmcommand.RequestDigest(orgDigest(q)), hcmcommand.ObjectKey(caseRef(t.record.ID)),
		hcmcommand.ActionCodeIn("PER_"+q.Action, "WF_PER_"+q.Action), hcmcommand.Or(hcmcommand.ActorKey(key), hcmcommand.ActorKeyHasPrefix(key+":d:"))).
		Select(hcmcommand.FieldActorKey).Only(t.ctx)
	if ent.IsNotFound(err) {
		return "", nil
	}
	// 同一份请求不能指向多份委托。
	if ent.IsNotSingular(err) {
		return "", ErrConflict
	}
	if err != nil {
		return "", err
	}
	return c.ActorKey, nil
}

// pastReceipt 找到原命令的唯一已办任务后，再核实当前办理人和当时的委托。
func (t *approvalTicket) pastReceipt(q *api.PersonnelApprovalAction, c *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	state, err := t.decisionState(q, c)
	if err != nil {
		return nil, err
	}
	row := t.decisionTask(q, state)
	if row == nil || !t.sameDecisionActor(row, c) || !t.decisionAuthorized(row) {
		return nil, ErrForbidden
	}
	// 与首次退回相同，实办人还须保有该节点独立的退回权。
	if q.Action == "RETURN" && !t.permit(t.me, "return", row.NodeCode, "PENDING") {
		return nil, ErrForbidden
	}
	return t.nodeReceipt(row.NodeCode)
}

// decisionAuthorized 按冻结步骤重验双方范围与回避，只核原指派，不让其他现行候选替代或干扰已办决定。
func (t *approvalTicket) decisionAuthorized(row *ent.HcmTask) bool {
	route := t.approvalCandidates(row.StepNo)
	for _, c := range route.Candidates {
		// 指派原件必须与当前实名绑定、原应办成员和原委托逐项相符。
		if c.Assignee != workActor(t.me) || int64(c.Principal.MemberID) != valueOf(row.PrincipalMemberID) || t.delegationID(c) != valueOf(row.DelegationID) {
			continue
		}
		route.Candidates = []flow.Candidate{c}
		_, err := flow.Resolve(route)
		return err == nil
	}
	return false
}

// decisionState 原事件绑定修订和旧版本。终审推进到 APPROVED，接收后仍待办或下一步受阻。
func (t *approvalTicket) decisionState(q *api.PersonnelApprovalAction, c *ent.HcmCommand) (string, error) {
	if c.ResultRef != fmt.Sprint(t.row.ID) || c.Outcome != "COMPLETED" {
		return "", ErrConflict
	}
	e, err := t.Tx.HcmEvent.Query().Where(hcmevent.TenantID(c.TenantID), hcmevent.BookID(t.row.BookID), hcmevent.CommandID(c.ID),
		hcmevent.ActorKey(c.ActorKey), hcmevent.EventCode(c.ActionCode), hcmevent.ObjectKey(c.ObjectKey)).Only(t.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return "", ErrConflict
	}
	if err != nil {
		return "", err
	}
	// 使用当时的回执，不能从当前已前移的审批状态推断办理节点。
	var log workLog
	if json.Unmarshal(e.Details, &log) != nil || log.Revision != t.row.RevisionNo || fmt.Sprint(valueOf(e.PreviousVersion)) != q.ExpectedVersion {
		return "", ErrConflict
	}
	state, _ := log.Receipt.(string)
	return state, nil
}

// decisionTask 同一修订只能退回一次。非终审批准只可能是两步中的第一步。
func (t *approvalTicket) decisionTask(q *api.PersonnelApprovalAction, state string) *ent.HcmTask {
	var found *ent.HcmTask
	for _, r := range t.tasks {
		if r.Generation != q.Generation || valueOf(r.HandledBy) != int64(t.Actor.UserID) || valueOf(r.AssigneeBindingID) != t.me.BindingID {
			continue
		}
		// 严格按本单冻结步骤还原节点，不依赖主键或任务的读取顺序。
		if r.StepNo < 1 || int(r.StepNo) > len(t.fixed.rule.Nodes) || t.fixed.rule.Nodes[r.StepNo-1].Code != r.NodeCode {
			return nil
		}
		if !decisionMatches(r, q.Action, state, t.Value.Frozen.Steps) {
			continue
		}
		if found != nil {
			return nil
		}
		found = r
	}
	return found
}

// decisionMatches 只读关系相符的原决定，重派关闭、异常退回不属于该命令。
func decisionMatches(r *ent.HcmTask, action, state string, steps int32) bool {
	if action == "RETURN" {
		return state == "RETURNED" && r.State == "RETURNED"
	}
	if r.State != "APPROVED" {
		return false
	}
	switch state {
	case "APPROVED":
		return r.StepNo == steps
	case "PENDING", "BLOCKED":
		return steps == 2 && r.StepNo == 1
	}
	return false
}

// sameDecisionActor 复查旧任务绑定的实际委托。升级前的受理主体不含委托后缀，仍须核验原件有效。
func (t *approvalTicket) sameDecisionActor(row *ent.HcmTask, c *ent.HcmCommand) bool {
	key := t.personnelActor(t.me.BindingID)
	if row.DelegationID == nil {
		return c.ActorKey == key
	}
	delegated, err := t.delegatedApprovalActor(key, row)
	return err == nil && (c.ActorKey == delegated || c.ActorKey == key && strings.HasPrefix(c.ActionCode, "WF_PER_"))
}
