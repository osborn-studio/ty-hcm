// 写入固定审批任务及预约占用。批准后只生成待执行指令。
package directory

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
)

// openApproval 任务记录同时绑定应办、实际处理人及核准委托。
func (t *approvalTicket) openApproval() error {
	v := t.Value
	if v.Step < 1 || int(v.Step) > len(t.fixed.rule.Nodes) {
		return ErrConflict
	}
	node := t.fixed.rule.Nodes[v.Step-1]
	b := t.Tx.HcmTask.Create().SetTenantID(t.row.TenantID).SetBookID(t.Actor.BookID).SetRevisionID(t.row.ID).
		SetNodeCode(node.Code).SetStepNo(v.Step).SetGeneration(v.Generation)
	if node.RoleID > 0 {
		b.SetRoleID(int64(node.RoleID))
	}
	// 新原单一代一任务，决定前不指定任何实办人。
	if t.pool != nil {
		return t.openPool(b)
	}
	if v.State == "BLOCKED" {
		return b.SetState("BLOCKED").SetIssueCode(v.IssueCode).SetResolution([]byte("{}")).Exec(t.ctx)
	}
	return t.assignCurrent(b)
}

// assignCurrent 旧流程的单人指派必须按完整资格和绑定核实，不能只比对账号。
func (t *approvalTicket) assignCurrent(b *ent.HcmTaskCreate) error {
	v := t.Value
	c, err := currentCandidate(t.approvalRoute(v.Step))
	if err != nil || c.Assignee != v.Assignee {
		return ErrConflict
	}
	return t.writeAssignment(b, c)
}

// writeAssignment 委托和双方的绑定须与本次核准候选一致。
func (t *approvalTicket) writeAssignment(b *ent.HcmTaskCreate, c flow.Candidate) error {
	raw, err := json.Marshal(map[string]any{"rule": t.fixed.row.ID, "proof": orgDigest(c)})
	if err != nil {
		return err
	}
	// 没有委托时只能由原应办人处理。
	if c.Delegation != nil {
		id := t.delegationID(c)
		if id <= 0 {
			return ErrConflict
		}
		b.SetDelegationID(id)
	}
	return b.SetState("OPEN").SetResolution(raw).SetPrincipalMemberID(int64(c.Principal.MemberID)).
		SetAssigneeMemberID(int64(c.Assignee.MemberID)).SetAssigneeBindingID(c.Assignee.BindingID).Exec(t.ctx)
}

// readyEntry 指令引用原始发起身份，不使用当前终审人的身份。
func (t *approvalTicket) readyEntry() error {
	v := t.Value
	key := t.revisionRef()
	effect := flow.Effect{TenantID: t.Actor.TenantID, BookID: t.Actor.BookID, InstructionKey: key, HandlerCode: t.handlerCode(), EffectKey: key, InputDigest: v.Frozen.Digest}
	value := flow.Execution{Identity: effect, Version: 1, State: "READY", DueAt: v.Frozen.EffectiveAt, InitiatorKey: v.Owner.PersonKey}
	in := flowstore.NewExecution{RevisionID: t.row.ID, InitiatorBindingID: v.Owner.BindingID, OwnerMemberID: int64(v.Owner.MemberID), ExecutorKey: t.handlerCode(), Value: value}
	var err error
	t.execution, err = flowstore.Create(t.ctx, t.Tx, in)
	return err
}

// hold 预留批准额度，唯一约束和期间排他约束兜底并发争抢。
func (t *approvalTicket) hold() error {
	s := t.seat
	end, err := t.holdUntil()
	if err != nil {
		return err
	}
	// 原受理号和批准日期是预占的唯一依据。
	err = t.Tx.HcmPerSeat.Create().SetNillableValidUntil(end).SetTenantID(t.row.TenantID).SetOriginBookID(t.row.BookID).SetRevisionID(t.row.ID).
		SetSegmentNo(t.body.Segment).SetValidFrom(t.day).SetQuotaKey(s.Quota).SetUnitKey(s.Unit).
		SetOccupancyKey(t.body.Data.GetOccupancyKey()).SetShareKey(s.Share).SetAmount(s.Amount).SetState("HELD").Exec(t.ctx)
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	return err
}

// releaseHeld 仅释放本次原单和段号尚未转实的记录，零预占政策不创建补偿对象。
func (t *approvalTicket) releaseHeld(proof string) error {
	r := t.row
	seat, err := t.Tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(r.TenantID), hcmperseat.OriginBookID(r.BookID), hcmperseat.RevisionID(r.ID),
		hcmperseat.SegmentNo(t.body.Segment)).ForUpdate().Only(t.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if seat.State != "HELD" || seat.SegmentID != nil {
		return ErrConflict
	}
	// 已经转实或变更版本不能再次释放。
	return t.Tx.HcmPerSeat.UpdateOne(seat).Where(hcmperseat.State("HELD"), hcmperseat.Version(seat.Version), hcmperseat.SegmentIDIsNil()).
		SetState("RELEASED").SetReleaseRef(proof).SetReleasedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
}

// openPool 仅当前活动步建真实待办。整组失败时由命令事务一并回滚。
func (t *approvalTicket) openPool(b *ent.HcmTaskCreate) error {
	v := t.Value
	rows := t.pool.routes[v.Step-1]
	proof, err := json.Marshal(map[string]any{"rule": v.Frozen.RuleID, "proof": orgDigest(rows), "pairs": delegationPairs(rows)})
	if err != nil {
		return err
	}
	// 分派摘要附带委托双方授权号，实际候选留在对应的池行。
	b.SetResolution(proof).SetPoolMode(true)
	if v.State == "BLOCKED" {
		return b.SetState("BLOCKED").SetIssueCode(v.IssueCode).Exec(t.ctx)
	}
	if len(rows) == 0 {
		return ErrConflict
	}
	task, err := b.SetState("OPEN").Save(t.ctx)
	if err != nil {
		return err
	}
	return t.insertPool(task, rows)
}

// insertPool 批量登记同一步的有效来源，授权原件和代次逐行绑定。
func (t *approvalTicket) insertPool(task *ent.HcmTask, rows []poolAssignment) error {
	builders := make([]*ent.HcmPerTaskPoolCreate, 0, len(rows))
	// 身份取当前正式成员，绝不使用预览提供的账号。
	for _, s := range rows {
		a := s.Candidate.Assignee
		b := t.Tx.HcmPerTaskPool.Create().SetTenantID(task.TenantID).SetBookID(task.BookID).SetTaskID(task.ID).
			SetGeneration(task.Generation).SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).
			SetSourceKey(s.Key).SetBasisDigest(s.Basis)
		if s.Candidate.Delegation != nil {
			b.SetPrincipalKey(s.Candidate.Principal.PersonKey)
		}
		builders = append(builders, b)
	}
	return t.Tx.HcmPerTaskPool.CreateBulk(builders...).Exec(t.ctx)
}
