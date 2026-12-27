// 池化审批和待提交登记已在真实流程接入，在途人数只取真实原单当前的办理来源。
package directory

import (
	"errors"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
)

// pooled 尚未结束的池化任务和待提交阶段只按真实来源计数，旧指派和核对仍沿用原判定。
func (x *fieldQueue) pooled(row *ent.HcmPerDocket, tasks []*ent.HcmTask) bool {
	if len(tasks) > 0 {
		return tasks[0].PoolMode
	}
	return row.Stage == "SUBMIT"
}

// realCases 只取本账套内按真实来源计数的原单。人数核对只计本账套，他账套登记一律按受阻处理。
func (x *fieldQueue) realCases() ([]int64, map[int64]*ent.HcmCase, error) {
	var ids []int64
	seen := map[int64]bool{}
	for _, row := range x.rows {
		if row.BookID != x.Actor.BookID || !x.pooled(row, x.tasks[row.RevisionID]) || seen[row.CaseID] {
			continue
		}
		seen[row.CaseID], ids = true, append(ids, row.CaseID)
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	// 已锁定的原单在同一事务内读取完整行，原单锁内没有新增对象。
	cases, err := x.Tx.HcmCase.Query().Where(c.TenantID(x.tenant), c.IDIn(ids...)).Order(ent.Asc(c.FieldID)).All(x.ctx)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]*ent.HcmCase, len(cases))
	for _, row := range cases {
		byID[row.ID] = row
	}
	return ids, byID, nil
}

// loadTickets 一次批量还原受影响原单的真实登记，不按单访问数据库。
func (x *fieldQueue) loadTickets() error {
	ids, byID, err := x.realCases()
	if err != nil || len(ids) == 0 {
		return err
	}
	// 负责人节点与企业工作台使用同一份组织基线。
	if err = x.loadTree(); err != nil {
		return err
	}
	all, err := x.approvalRows(ids, byID)
	// 登记与原单对不上时无法还原真实来源，相关单据按受阻计，不回落到推断的候选人。
	if x.unrestorable(err) {
		return nil
	}
	if err != nil {
		return err
	}
	x.tickets, x.ready = make(map[int64]*approvalTicket, len(all)), make(map[int64]bool, len(all))
	for _, t := range all {
		x.tickets[t.row.ID], x.ready[t.row.ID] = t, x.prepare(t)
	}
	return nil
}

// unrestorable 只有登记自身不自洽才视为无法还原，数据库等系统错误照常返回。
func (x *fieldQueue) unrestorable(err error) bool {
	return errors.Is(err, ErrConflict) || errors.Is(err, ErrForbidden)
}

// prepare 先换入拟采用的资料版，再按真实办理的前提选定当前规则。同一修订的多张登记只装配一次。
func (x *fieldQueue) prepare(t *approvalTicket) bool {
	x.proposedFields(t)
	// 与真实办理相同：门店已映射到当前组织，冻结或现行的规则仍然适用，否则当前无人能办。
	return t.entryStore(t.body.Object) == t.body.Store && t.selectRule() == nil
}

// proposedFields 受影响门店按拟采用的矩阵核对审批原件，未变动的门店沿用现行版。
func (x *fieldQueue) proposedFields(t *approvalTicket) {
	if t.pool != nil && slices.Contains(x.preview.Affected, uint32(t.pool.docket.OrgID)) {
		t.pool.fields.Matrix = x.next
	}
}

// realSources 只认真实原单当前的办理来源。无法还原的原单不推断任何候选人。
func (x *fieldQueue) realSources(row *ent.HcmPerDocket, people map[string]bool) bool {
	t := x.tickets[row.RevisionID]
	if t == nil || t.record.ID != row.CaseID || !x.ready[row.RevisionID] {
		return false
	}
	if t.pool != nil && t.pool.task != nil {
		return x.poolPeople(t, people)
	}
	return x.submitPeople(t, people)
}

// poolPeople 只统计与原池行同来源、同代次且未收回的当前候选。同人重获的另一份授权不继承旧待办。
func (x *fieldQueue) poolPeople(t *approvalTicket, people map[string]bool) bool {
	p := t.pool
	node := t.fixed.rule.Nodes[p.task.StepNo-1]
	// 入职同意还要求该来源当前有权核看全套原件。
	original := t.sourceKind() == "ENTRY" && node.Action == "approve"
	for _, s := range p.routes[p.task.StepNo-1] {
		key := x.people[uint32(s.Candidate.Assignee.MemberID)]
		if s.ID == 0 || key == "" || original && s.ViewSet == "" {
			continue
		}
		people[key] = true
	}
	return len(people) > 0
}

// submitPeople 待提交、退回或撤回的登记只有当前经办且仍具送审资格的人可以继续办理。
func (x *fieldQueue) submitPeople(t *approvalTicket, people map[string]bool) bool {
	handler, ok := t.currentHandler()
	// 已受理或已作废的单据不在本步骤；入职登记不在待提交阶段送审，交接中的单据也不能由原经办续办。
	if !ok || t.body.Handover || t.row.FormKey == "entry" || handler != t.Value.Owner || !slices.Contains([]string{"DRAFT", "RETURNED", "WITHDRAWN"}, t.Value.State) {
		return false
	}
	m := x.team.Members[handler.MemberID]
	key := x.people[handler.MemberID]
	// 绑定已更换的账号不沿用原经办资格。
	if m == nil || m.BindingID != handler.BindingID || key == "" {
		return false
	}
	if !t.permit(m, "entry", "submit", "DRAFT") {
		return false
	}
	people[key] = true
	return true
}
