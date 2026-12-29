// 先装载真实任务和原池，按账号、绑定和来源区分直接、受托与新授权。
package directory

import (
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/flow"
)

// attachPoolRows 只从同账套的真实任务反查来源，不能将丢失登记的池回落到旧式流程。
func (x *workSession) attachPoolRows(all []*approvalTicket) error {
	byID := map[int64]*personnelTaskPool{}
	var ids []int64
	// 新旧任务不得混用。
	for _, t := range all {
		for _, task := range t.tasks {
			if task.PoolMode != (t.pool != nil) {
				return ErrConflict
			}
			// 仅将已核实为池模式的真实任务加入批量回查。
			if task.PoolMode {
				ids = append(ids, task.ID)
				byID[task.ID] = t.pool
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return x.readPoolRows(ids, byID)
}

// readPoolRows 批量核对代次并保留已关闭来源用作原受理重试依据。
func (x *workSession) readPoolRows(ids []int64, tickets map[int64]*personnelTaskPool) error {
	rows, err := x.Tx.HcmPerTaskPool.Query().Where(pool.TenantID(int64(x.Actor.TenantID)), pool.BookID(x.Actor.BookID), pool.TaskIDIn(ids...)).
		Order(ent.Asc(pool.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	// 已按任务标识区分修订、步骤和代次。
	for _, row := range rows {
		id := valueOf(row.TaskID)
		p := tickets[id]
		p.stored[id] = append(p.stored[id], row)
	}
	return nil
}

// currentPool 活动期间须与本修订实际步骤、代次、接收记录一致。
func (t *approvalTicket) currentPool() error {
	p, v := t.pool, t.Value
	if v.State != "PENDING" && v.State != "BLOCKED" {
		return nil
	}
	if t.execution != nil || len(t.tasks) == 0 || v.Step != valueOf(t.row.CurrentStep) || v.Step < 1 || int(v.Step) > len(t.fixed.rule.Nodes) {
		return ErrConflict
	}
	// 每次只处理最后一个尚未关闭的步骤。
	a := t.tasks[len(t.tasks)-1]
	if a.StepNo != v.Step || a.Generation != v.Generation || a.NodeCode != t.fixed.rule.Nodes[v.Step-1].Code ||
		(v.State == "PENDING" && a.State != "OPEN") || (v.State == "BLOCKED" && a.State != "BLOCKED") {
		return ErrConflict
	}
	p.task = a
	received := slices.ContainsFunc(t.tasks, t.receivedTask)
	var err error
	p.current, err = p.plan.Current(v, received)
	return err
}

// availability 不以工作台当前登录人的权限替代整池判断。
func (p *personnelTaskPool) availability() error {
	if p.task == nil {
		return nil
	}
	var err error
	p.live, p.fresh, err = p.plan.Availability()
	return err
}

// include 非活动步生成首代，当前步重新核实原池和按原规则可重派的人选。
func (p *personnelTaskPool) include(step int32, s *poolAssignment) bool {
	if p.task == nil || p.task.StepNo != step {
		return p.plan.Include(step, s.PoolSource)
	}
	// 重查出来的新人不能办理旧任务。
	s.Generation, s.Recheck = p.task.Generation+1, true
	if !p.plan.Include(step, s.PoolSource) {
		return false
	}
	for _, r := range p.stored[p.task.ID] {
		if p.task.State == "OPEN" && r.ClosedAt == nil && r.Generation == p.task.Generation && s.matches(r) {
			s.ID, s.Version = r.ID, r.Version
			s.Generation, s.Recheck = r.Generation, false
			return p.plan.Include(step, s.PoolSource)
		}
	}
	return true
}

// matches 即便当前人有另一份相同动作权限，也不能沿用已撤的旧来源。
func (s poolAssignment) matches(r *ent.HcmPerTaskPool) bool {
	a := s.Candidate.Assignee
	principal := ""
	if s.Candidate.Delegation != nil {
		principal = s.Candidate.Principal.PersonKey
	}
	return r.BindingID == a.BindingID && r.MemberID == int64(a.MemberID) && r.ActorKey == a.PersonKey && valueOf(r.PrincipalKey) == principal &&
		r.SourceKey == s.Key && r.BasisDigest == s.Basis
}

// selectSource 选择本人稳定排序后的独立授权，并将其编号、代次和版本绑定到预览。
func (t *approvalTicket) selectSource(step int32, rows []poolAssignment) {
	p := t.pool
	if p.task == nil || step != p.task.StepNo {
		return
	}
	// 不能拿同人的新授权顶替原池行。
	for i, s := range rows {
		if s.ID != 0 && s.Candidate.Assignee == workActor(t.me) && (p.chosen == nil || p.chosen.ViewSet == "" && s.ViewSet != "") {
			p.chosen = &rows[i]
			p.plan.SourceKey = s.Key
		}
	}
}

// canHandlePool 无人时的恢复资格和正常审批资格互不代用。
func (t *approvalTicket) canHandlePool(action string, node flow.Node) bool {
	p := t.pool
	if p.task == nil {
		return false
	}
	if action == "APPROVE" || action == "RETURN" {
		return t.canDecidePool(action, node)
	}
	// 旧池还有人时不能无理由换人。
	if p.live || p.excluded[t.me.Person] || !t.independentHandler(workActor(t.me)) {
		return false
	}
	if action == "EXCEPTION_RETURN" {
		return !p.fresh && p.task.State == "BLOCKED" && t.permit(t.me, "exception_return", node.Code, "BLOCKED")
	}
	if action == "SUSPEND" && !p.fresh && p.task.State == "OPEN" || action == "REASSIGN" && p.fresh {
		return t.permit(t.me, "recover", node.Code, t.Value.State)
	}
	return false
}

// poolActions 同人多来源只显示一次，待办与实际办理共用资格和回避判断。
func (t *approvalTicket) poolActions(out *api.WorkItem) bool {
	if t.pool == nil {
		return false
	}
	if t.pool.task == nil {
		return true
	}
	// 只开放满足当前状态的动作，不能把受阻处理当作审批。
	for _, action := range []string{"WITHDRAW", "APPROVE", "RETURN", "REASSIGN", "SUSPEND", "EXCEPTION_RETURN"} {
		if t.canAct(action) {
			out.Actions = append(out.Actions, action)
			out.Pending = out.Pending || action == "APPROVE" || action == "RETURN"
		}
	}
	return true
}

// receivedTask 仅已核准且能定位实办绑定的首步，才算实际完成了接收。
func (t *approvalTicket) receivedTask(r *ent.HcmTask) bool {
	return r.StepNo == 1 && r.State == "APPROVED" && r.HandledBy != nil && r.AssigneeBindingID != nil && r.NodeCode == t.fixed.rule.Nodes[0].Code
}

// approvalSourceReady 入职审批与重派名单共用原件查看要求。
func (t *approvalTicket) approvalSourceReady(s *poolAssignment) bool {
	return t.sourceKind() != "ENTRY" || s != nil && s.ViewSet != ""
}

// canDecidePool 终审入职需本人原件查看资格，退回还需专门授权。
func (t *approvalTicket) canDecidePool(action string, node flow.Node) bool {
	p := t.pool
	if action == "APPROVE" && !t.approvalSourceReady(p.chosen) {
		return false
	}
	return p.live && p.chosen != nil && (action != "RETURN" || t.permit(t.me, "return", node.Code, "PENDING"))
}
