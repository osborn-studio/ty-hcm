// 暂停和重派按处置证据核实旧任务。首办要求的空池条件不适用于只读回查。
package directory

import (
	"encoding/json"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// recoveryBasis 仅使用 poolEvidence 记录的原任务、当时的步骤与处置凭据。
type recoveryBasis struct {
	Task       int64  // 受理时被暂停或关闭的任务。
	Step       int32  // 原节点，同一代可以有两步。
	Generation int32  // 原任务代次，不能用新池代次。
	Rule       int64  // 原修订冻结规则。
	Proof      string // 原处置预览。
	Request    string // 命令摘要。
}

// poolRecovery 只有暂停与重派按处置证据回查，退回另核后继稿。
func poolRecovery(action string) bool {
	return action == "SUSPEND" || action == "REASSIGN"
}

// recoveryAuthority 原事件和处置证据必须都指向该修订，再核当前的独立处置权限。
func (t *approvalTicket) recoveryAuthority(q *api.PersonnelApprovalAction, c *ent.HcmCommand) error {
	state, err := t.decisionState(q, c)
	if err != nil {
		return err
	}
	if q.Action == "REASSIGN" && state != "PENDING" || q.Action == "SUSPEND" && state != "BLOCKED" {
		return ErrConflict
	}
	task, err := t.recoveryTask(q, c)
	if err != nil {
		return err
	}
	// 暂停只能从待办开始。重派从受阻发起时旧任务仍保留原问题码。
	before := "PENDING"
	if q.Action == "REASSIGN" && task.IssueCode != nil {
		before = "BLOCKED"
	}
	if t.pool.excluded[t.me.Person] || !t.independentHandler(workActor(t.me)) || !t.permit(t.me, "recover", task.NodeCode, before) {
		return ErrForbidden
	}
	return nil
}

// recoveryTask 原任务后续可能再次流转，不能用最新实办人或最新开放任务替代当时的证据。
func (t *approvalTicket) recoveryTask(q *api.PersonnelApprovalAction, c *ent.HcmCommand) (*ent.HcmTask, error) {
	row, err := t.Tx.HcmPerEvidence.Query().Where(e.TenantID(c.TenantID), e.BookID(t.row.BookID), e.CommandID(c.ID), e.EventKey(q.Action),
		e.RevisionID(t.row.ID), e.MemberID(int64(t.me.MembershipID)), e.BindingID(t.me.BindingID), e.ActorKey(t.me.Person)).Only(t.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	// 同代两步均按本单实际冻结节点和原请求校验。
	var b recoveryBasis
	if json.Unmarshal(row.Basis, &b) != nil || b.Rule != t.fixed.row.ID || b.Request != c.RequestDigest || b.Proof != q.Proof ||
		b.Generation != q.Generation || b.Step < 1 || int(b.Step) > len(t.fixed.rule.Nodes) {
		return nil, ErrConflict
	}
	for _, task := range t.tasks {
		if b.matches(task, t.fixed.rule.Nodes[b.Step-1].Code) {
			return task, nil
		}
	}
	return nil, ErrConflict
}

// matches 任务标识、代次和原节点必须来自同一份处置依据。
func (b recoveryBasis) matches(task *ent.HcmTask, node string) bool {
	return task.ID == b.Task && task.PoolMode && task.Generation == b.Generation && task.StepNo == b.Step && task.NodeCode == node
}
