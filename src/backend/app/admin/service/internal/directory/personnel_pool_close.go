// 抢办的条件更新、逐来源关闭和留证都从属于原单的一笔人事命令。
package directory

import (
	"encoding/json"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	task "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// closeTask 按原任务版本原子认领，仍保留组织和旧单原有的单人路径。
func (t *approvalTicket) closeTask(q *api.WorkAction) error {
	if t.pool == nil {
		return t.ticket.closeTask(q)
	}
	a := t.pool.task
	if a == nil || a.Generation != q.Generation {
		return ErrConflict
	}
	// 先确认原步骤没有被其他办理先占。
	b := t.Tx.HcmTask.UpdateOne(a).Where(task.TenantID(a.TenantID), task.BookID(a.BookID), task.RevisionID(t.row.ID),
		task.PoolMode(true), task.StepNo(a.StepNo), task.Generation(a.Generation), task.NodeCode(a.NodeCode), task.State(a.State), task.Version(a.Version)).
		SetUpdatedAt(t.Now).SetHandledBy(int64(t.Actor.UserID)).SetHandledAt(t.Now).AddVersion(1)
	if err := t.resolvePoolTask(b, q.Action); err != nil {
		if ent.IsNotFound(err) {
			return ErrConflict
		}
		return err
	}
	return t.closeSources(a)
}

// resolvePoolTask 决定时才写应办、实办和委托，恢复和撤销不冒充原审批人。
func (t *approvalTicket) resolvePoolTask(b *ent.HcmTaskUpdateOne, action string) error {
	switch action {
	case "SUSPEND":
		return b.SetState("BLOCKED").SetIssueCode(t.Value.IssueCode).Exec(t.ctx)
	case "REASSIGN", "WITHDRAW":
		return b.SetState("CLOSED").Exec(t.ctx)
	case "EXCEPTION_RETURN":
		b.SetPrincipalMemberID(int64(t.me.MembershipID))
	case "APPROVE", "RETURN":
		s := t.pool.chosen
		// 无获胜来源时不能把当前登录人写成任务实办人。
		if s == nil {
			return ErrConflict
		}
		b.SetPrincipalMemberID(int64(s.Candidate.Principal.MemberID))
		if id := t.delegationID(s.Candidate); id > 0 {
			b.SetDelegationID(id)
		}
	default:
		return ErrConflict
	}
	return t.finishPoolTask(b, action)
}

// finishPoolTask 本人绑定和真实处理账号均随决定落库。
func (t *approvalTicket) finishPoolTask(b *ent.HcmTaskUpdateOne, action string) error {
	// 受理重试用原步骤的凭据定位，不与同代的另一节点混用。
	if s := t.pool.chosen; s != nil && action != "EXCEPTION_RETURN" {
		raw, err := json.Marshal(poolResult{Pool: s.ID, Proof: t.proof, Dispatch: t.pool.task.Resolution})
		if err != nil {
			return err
		}
		b.SetResolution(raw)
	}
	b.SetAssigneeMemberID(int64(t.me.MembershipID)).SetAssigneeBindingID(t.me.BindingID)
	if action == "APPROVE" {
		return b.SetState("APPROVED").Exec(t.ctx)
	}
	return b.SetState("RETURNED").SetReason(t.Value.Reason).Exec(t.ctx)
}

// closeSources 同步关闭全体本代待办，旧行条件不再满足则整笔回滚。
func (t *approvalTicket) closeSources(a *ent.HcmTask) error {
	var versions []predicate.HcmPerTaskPool
	// 含失权者，不能让其在恢复资格后重复抢办。
	for _, r := range t.pool.stored[a.ID] {
		if r.ClosedAt == nil {
			versions = append(versions, pool.And(pool.ID(r.ID), pool.Version(r.Version)))
		}
	}
	// 只有受阻任务才允许本代没有可关闭的候选行。
	if len(versions) == 0 {
		if a.State != "BLOCKED" {
			return ErrConflict
		}
		return nil
	}
	n, err := t.Tx.HcmPerTaskPool.Update().Where(pool.TenantID(a.TenantID), pool.BookID(a.BookID), pool.TaskID(a.ID),
		pool.Generation(a.Generation), pool.ClosedAtIsNil(), pool.Or(versions...)).AddVersion(1).SetUpdatedAt(t.Now).SetClosedAt(t.Now).Save(t.ctx)
	if err == nil && n != len(versions) {
		return ErrConflict
	}
	return err
}

// poolEvidence 原单命令就是本次审批的唯一证据来源。
func (t *approvalTicket) poolEvidence(c *ent.HcmCommand) error {
	if t.pool == nil || t.pool.task == nil {
		return nil
	}
	a := t.pool.task
	role := t.poolRole(c)
	// 不将未生效的意见、授权明文或材料写入证据。
	source, principal := t.winner(role)
	raw, err := json.Marshal(map[string]any{"task": a.ID, "step": a.StepNo, "version": a.Version, "generation": a.Generation,
		"pool": source, "proof": t.proof, "rule": t.fixed.row.ID, "request": c.RequestDigest})
	if err != nil {
		return err
	}
	err = t.Tx.HcmPerEvidence.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRevisionID(a.RevisionID).
		SetMemberID(int64(t.me.MembershipID)).SetBindingID(t.me.BindingID).SetActorKey(t.me.Person).SetNillablePrincipalKey(principal).
		SetCommandID(c.ID).SetEventKey(role).SetEdition(t.Value.Version).SetBasis(raw).SetDigest(orgDigest(raw)).Exec(t.ctx)
	if err != nil {
		return err
	}
	return t.participate(c.ID, role, principal)
}

// winner 只有真实接收、审批或退回写入选中来源，其余处置依据另行授权。
func (t *approvalTicket) winner(role string) (int64, *string) {
	s := t.pool.chosen
	if s == nil || role != "APPROVE" && role != "RETURN" && role != "RECEIVE" {
		return 0, nil
	}
	if s.Candidate.Delegation == nil {
		return s.ID, nil
	}
	return s.ID, &s.Candidate.Principal.PersonKey
}

// participate 保留处理人和委托人的历史身份，后续接手不能冒作独立经办人。
func (t *approvalTicket) participate(command int64, role string, principal *string) error {
	// 事件沿用动作名，参与角色遵循 0008 的批准核对口径。
	switch role {
	case "APPROVE":
		role = "APPROVER"
	case "RECEIVE", "HANDLER", "SUBMITTER":
	default:
		return nil
	}
	i := perstore.DocketParticipant{Docket: t.pool.docket, CommandID: command, Actor: workActor(t.me), Role: role, Principal: valueOf(principal)}
	return i.Add(t.ctx, t.Tx)
}

// poolRole 同一个同意动作在接收步骤必须以接收身份记录。
func (t *approvalTicket) poolRole(c *ent.HcmCommand) string {
	a := t.pool.task
	role := c.ActionCode[len("PER_"):]
	if role == "APPROVE" && t.fixed.rule.Nodes[a.StepNo-1].Action == "receive" {
		role = "RECEIVE"
	}
	return role
}
