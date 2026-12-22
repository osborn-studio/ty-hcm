package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
)

// advanceTask 关闭旧待办后，按已计算的下一状态创建唯一新代次或执行指令。
func (t *ticket) advanceTask(before flow.Revision, q *api.WorkAction) error {
	if before.Step > 0 {
		if err := t.closeTask(q); err != nil {
			return err
		}
		if q.Action == "SUSPEND" {
			return nil
		}
	}
	if t.Value.State == "APPROVED" {
		return t.createInstruction()
	}
	if t.Value.Step == 0 {
		return nil
	}
	return t.openTask()
}

// closeTask 被撤销的任务不能再次被认领。
func (t *ticket) closeTask(q *api.WorkAction) error {
	if len(t.tasks) == 0 {
		return ErrConflict
	}
	old := t.tasks[len(t.tasks)-1]
	if old.Generation != q.Generation || old.State != "OPEN" && old.State != "BLOCKED" {
		return ErrConflict
	}
	b := t.Tx.HcmTask.UpdateOne(old).Where(hcmtask.Version(old.Version)).AddVersion(1).SetUpdatedAt(t.Now).
		SetState("CLOSED").SetHandledBy(int64(t.Actor.UserID)).SetHandledAt(t.Now)
	switch q.Action {
	case "APPROVE":
		b.SetState("APPROVED")
	case "RETURN", "EXCEPTION_RETURN":
		b.SetState("RETURNED").SetReason(t.Value.Reason)
	case "SUSPEND":
		b.SetState("BLOCKED").SetIssueCode(t.Value.IssueCode)
	}
	return b.Exec(t.ctx)
}

// openTask 只有按当前规则解析出的唯一非本人候选可处于开放状态。
func (t *ticket) openTask() error {
	v, r := t.Value, t.rule()
	if r == nil || v.Step < 1 || int(v.Step) > len(r.rule.Nodes) {
		return ErrConflict
	}
	n := r.rule.Nodes[v.Step-1]
	b := t.Tx.HcmTask.Create().SetTenantID(int64(t.Actor.TenantID)).SetBookID(t.Actor.BookID).
		SetRevisionID(t.row.ID).SetNodeCode(n.Code).SetStepNo(v.Step).SetGeneration(v.Generation)
	if n.RoleID > 0 {
		b.SetRoleID(int64(n.RoleID))
	}
	if v.State == "BLOCKED" {
		return b.SetState("BLOCKED").SetIssueCode(v.IssueCode).SetResolution([]byte("{}")).Exec(t.ctx)
	}
	return t.assignTask(b)
}

// assignTask 按同一解析结果保存应办、实办与委托，不存候选人的个人资料。
func (t *ticket) assignTask(b *ent.HcmTaskCreate) error {
	c, err := t.selected(t.Value.Step)
	if err != nil || c.Assignee != t.Value.Assignee {
		return ErrConflict
	}
	raw, err := json.Marshal(map[string]any{"rule": t.Value.Frozen.RuleID, "proof": orgDigest(c)})
	if err != nil {
		return err
	}
	if c.Delegation != nil {
		id := t.delegationID(c)
		if id < 1 {
			return ErrConflict
		}
		b.SetDelegationID(id)
	}
	return b.SetState("OPEN").SetResolution(raw).SetPrincipalMemberID(int64(c.Principal.MemberID)).
		SetAssigneeMemberID(int64(c.Assignee.MemberID)).SetAssigneeBindingID(c.Assignee.BindingID).Exec(t.ctx)
}

// createInstruction 批准只产生一条待投递指令，随后独立核验执行条件。
func (t *ticket) createInstruction() error {
	v := t.Value
	key := t.instructionKey()
	identity := flow.Effect{TenantID: t.Actor.TenantID, BookID: t.Actor.BookID, InstructionKey: key, HandlerCode: "HOLO_ORG",
		EffectKey: key, InputDigest: v.Frozen.Digest}
	value := flow.Execution{Identity: identity, Version: 1, State: "READY", DueAt: v.Frozen.EffectiveAt, InitiatorKey: v.Owner.PersonKey}
	in := flowstore.NewExecution{RevisionID: t.row.ID, InitiatorBindingID: v.Owner.BindingID, OwnerMemberID: int64(v.Owner.MemberID), ExecutorKey: "HOLO_ORG", Value: value}
	var err error
	t.execution, err = flowstore.Create(t.ctx, t.Tx, in)
	return err
}
