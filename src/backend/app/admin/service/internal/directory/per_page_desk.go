// 工作台只补充当前可见的待办、发起和已办内容，不扩大单据或原件读取范围。
package directory

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/proto"
)

// deskPages 先按标准工作流取本人动作，再批量投影人员资料，最后统一筛选和计数。
func (x *workSession) deskPages(w Workflow, q *api.DeskQuery, out *api.WorkDesk) error {
	out.CanResolveBlocked = x.blockedMenu()
	all, err := x.approvalTickets(0)
	if err != nil {
		return err
	}
	history, err := x.deskHistory(all)
	if err != nil {
		return err
	}
	rows := w.deskTickets(all, q, out, history)
	if err = x.cardReminders(rows); err != nil {
		return err
	}
	if err = x.addDeskRows(rows, q, out); err != nil {
		return err
	}
	// 独立核对任务在当前账套下单独核权。
	return x.finishDesk(out, q, all)
}

// finishDesk 各核对任务先独立核验资格，再混排。
func (x *workSession) finishDesk(out *api.WorkDesk, q *api.DeskQuery, all []*approvalTicket) error {
	if err := x.cardTasks(out, q, all); err != nil {
		return err
	}
	if err := x.oldStaffDesk(out, q); err != nil {
		return err
	}
	if err := x.deskNameTasks(out, q); err != nil {
		return err
	}
	sortDesk(out, q.Tab)
	return nil
}

// deskRow 仅在当前待办中使用审批或接收资格，经办和执行分列核权。等接收时只限定接收人看四项，经办仍按经办资格看自己的单。
func (t *approvalTicket) deskRow(i *api.WorkItem) *pageTicket {
	p := &pageTicket{t: t, item: i, doc: t.owners.docket, duty: "approvalView", home: true}
	if i.Mine {
		p.duty = "handle"
	}
	if !i.Mine && t.pool != nil && t.pool.task != nil && t.pool.task.NodeCode == "receive" {
		p.duty, p.other, p.home = "receive", true, false
		i.RequiredAction = proto.String("确认接收")
	}
	// 执行人只读到岗资料。
	if !i.Pending && !i.Mine && !i.Handled {
		p.duty = ""
		if t.owners.docket.Kind == "ENTRY" && t.arrivalPermitFor(t.me) {
			p.duty = "arrivalView"
		}
	}
	p.blockedView()
	p.initRow()
	return p
}

// addDeskRows 老任务和其他独立事项不虚构三类单据阶段。
func (x *workSession) addDeskRows(rows []*pageTicket, q *api.DeskQuery, out *api.WorkDesk) error {
	if len(rows) == 0 {
		return nil
	}
	if err := x.pageFacts(rows); err != nil {
		return err
	}
	if err := x.deskValues(rows); err != nil {
		return err
	}
	for _, p := range rows {
		i := p.item
		p.deskColumns()
		p.deskStores(out, q.Tab)
		// 门店和关键词只在可见列上过滤。
		if q.StoreId != "" && !p.seesStore(q.StoreId) || !deskFilter(q, i, q.StoreId, i.Title) {
			continue
		}
		addWorkStatus(out, q.Tab, i, canResolveDesk(i))
	}
	return nil
}

// deskColumns 显示进度和解释，不改变旧动作标识。
func (p *pageTicket) deskColumns() {
	i, r := p.item, p.row
	p.deskType()
	i.EmployeeName, i.StaffNo = r.EmployeeName, r.StaffNo
	i.StoreName, i.PositionName = r.StoreName, r.PositionName
	if !p.home {
		i.StoreName, i.PositionName = r.OtherStoreName, r.OtherPositionName
	}
	i.EffectiveOn, i.Content = r.EffectiveOn, r.Content
	if progress, ok := p.facts.Progress(p.access); ok {
		i.Progress, i.Waiting, i.Situation = proto.String(progress.Label), proto.String(progress.Waiting), proto.String(progress.Next)
	}
	// 送审前触发的同名任务独立于审批。
	if p.facts.NameReview && i.Mine {
		i.Situation = proto.String("等待另一位 HR 核对同名员工")
	}
	if p.read("opinion") && i.Handled {
		p.deskOpinion()
	}
	p.blockedReason()
}

// deskType 各页签以同一版原单为准，历史代理任务也保留具体办理方向。
func (p *pageTicket) deskType() {
	i, r := p.item, p.row
	i.Kind, i.RevisionId = p.doc.Kind, r.RevisionId
	// 保留原单路由，关联操作按本次送审目的给出独立类型。
	if kind := p.t.deskDocument(); kind != "" {
		i.DocumentKind = proto.String(kind)
	}
}

// deskTimes 时间取本次修订提交或创建时刻，处理结果按当前绑定的实际决定。
func (t *approvalTicket) deskTimes(i *api.WorkItem) {
	at := t.row.CreatedAt
	owner := t.Value.Owner
	if t.row.SubmittedAt != nil {
		at = *t.row.SubmittedAt
		owner = t.Value.Submitter
	}
	i.SubmittedAt = proto.String(at.UTC().Format(time.RFC3339))
	if m := t.team.Members[owner.MemberID]; m != nil && m.BindingID == owner.BindingID {
		i.Submitter = proto.String(m.Name)
	}
	if i.Pending {
		i.RequiredAction = proto.String("审批")
	}
	// 已办理只读取当前绑定的本人步骤。
	for _, task := range t.tasks {
		if i.Handled && valueOf(task.HandledBy) == int64(t.Actor.UserID) && valueOf(task.AssigneeBindingID) == t.me.BindingID && task.HandledAt != nil {
			i.HandledAt = proto.String(task.HandledAt.UTC().Format(time.RFC3339))
			i.Decision = proto.String(map[string]string{"APPROVED": "同意", "RETURNED": "退回"}[task.State])
		}
	}
}

// deskOpinion 只展示本人已办理的对应步骤意见。
func (p *pageTicket) deskOpinion() {
	for _, task := range p.t.tasks {
		if task.HandledAt != nil && task.HandledAt.UTC().Format(time.RFC3339) == p.item.GetHandledAt() && valueOf(task.AssigneeBindingID) == p.t.me.BindingID {
			p.item.Opinion = task.Reason
		}
	}
}

// blockedReason 卡住时间取任务或执行指令的变更时间，不用查询时间替代。
func (p *pageTicket) blockedReason() {
	i := p.item
	resolve := canResolveDesk(i)
	if !resolve && (!i.Mine || !p.ownerBlocked()) {
		return
	}
	step, since := p.blockedStep()
	i.BlockedStep, i.BlockedSince = proto.String(step), proto.String(since.UTC().Format(time.RFC3339))
	kind, reason := p.blockedKind()
	i.BlockedKind, i.BlockedReason, i.DocumentKind = proto.String(kind), proto.String(reason), proto.String(p.blockedDocument())
	i.Reason, i.NextStep = reason, proto.String(p.blockedNext())
	if resolve {
		i.RequiredAction = proto.String("处理受阻单据")
	}
}

// blockedStep 审批与执行取各自最后更新时间。
func (p *pageTicket) blockedStep() (string, time.Time) {
	i, t := p.item, p.t
	step, since := "审批", t.row.UpdatedAt
	if t.pool != nil && t.pool.task != nil {
		since = t.pool.task.UpdatedAt
		if t.pool.task.NodeCode == "receive" {
			step = "接收确认"
		}
		i.Reason = "当前没有可处理的审批人"
	}
	// 执行受阻时采用指令信息。
	if t.execution != nil {
		step, since = "审批后办理", t.execution.UpdatedAt
		i.Reason = "办理受阻，请核查当前依据"
		if i.Issue == "PER_PERIOD_LOCK" {
			i.Reason = "日期所在期间已锁定"
		}
	}
	return step, since
}

// canResolveDesk 仅当前实有处置权的用户可见受阻页签。
func canResolveDesk(i *api.WorkItem) bool {
	for _, action := range i.Actions {
		switch action {
		case "VIEW_BLOCKED", "SUSPEND", "REASSIGN", "EXCEPTION_RETURN", "RESTORE", "TERMINATE", "CHECK":
			return true
		}
	}
	return false
}

// deskFilter 处理页按实际处理时间，其他列表按提交时间。
func deskFilter(q *api.DeskQuery, i *api.WorkItem, store, matter string) bool {
	if q.Matter != "" && q.Matter != matter || q.StoreId != "" && q.StoreId != store {
		return false
	}
	if q.Keyword != "" && q.Keyword != i.GetEmployeeName() && q.Keyword != i.GetStaffNo() {
		return false
	}
	stamp := deskStamp(i, q.Tab)
	if len(stamp) >= 10 {
		stamp = stamp[:10]
	}
	return (pageFilter{from: q.From, to: q.To}).contains(stamp)
}

// deskStamp 统一筛选与排序采用的事件。
func deskStamp(i *api.WorkItem, tab string) string {
	if tab == "handled" {
		return i.GetHandledAt()
	}
	return i.GetSubmittedAt()
}

// sortDesk 同时刻按原单号、任务号稳定分页。
func sortDesk(out *api.WorkDesk, tab string) {
	slices.SortFunc(out.Items, func(a, b *api.WorkItem) int {
		return cmp.Or(cmp.Compare(deskStamp(b, tab), deskStamp(a, tab)), cmp.Compare(b.CaseId, a.CaseId), cmp.Compare(b.ResultRef, a.ResultRef))
	})
}

// deskNameTasks 只使用已复验当代任务池、本人和代理回避的同名任务。
func (x *workSession) deskNameTasks(out *api.WorkDesk, q *api.DeskQuery) error {
	if x.me == nil || q.Matter != "" && q.Matter != "同名核对" {
		return nil
	}
	rows, err := x.namePoolRows(0)
	if err != nil || len(rows) == 0 {
		return err
	}
	tasks, err := x.nameTaskPage(rows)
	if err != nil {
		return err
	}
	addNameDesk(tasks, out, q)
	return nil
}

// addNameDesk 同名待办只使用原有核对任务已授权的候选信息。
func addNameDesk(tasks *api.NameTaskPage, out *api.WorkDesk, q *api.DeskQuery) {
	for _, task := range tasks.Items {
		i := &api.WorkItem{Kind: "NAME", CaseId: task.CaseId, ResultRef: fmt.Sprint(task.ReviewId), Generation: task.Generation, Version: task.Version, Title: "同名核对", State: task.State, Business: "PER", Pending: true, Actions: []string{"REVIEW_NAME"}}
		i.RequiredAction = proto.String("核对同名员工")
		i.Content = proto.String("核实是否为同一人")
		if len(task.Candidates) == 1 {
			i.EmployeeName = proto.String(task.Candidates[0].DisplayName)
		}
		if deskFilter(q, i, "", i.Title) {
			addWork(out, q.Tab, i)
		}
	}
}

// deskTickets 只向获准查看单据的人投影资料。
func (w Workflow) deskTickets(all []*approvalTicket, q *api.DeskQuery, out *api.WorkDesk, history map[int64]deskDecision) []*pageTicket {
	var rows []*pageTicket
	for _, t := range all {
		old := history[t.record.ID]
		i := t.deskItem(old)
		if i == nil {
			continue
		}
		w.legacyActions(t, i)
		t.deskTimes(i)
		// 历史未登记任务不合成不存在的单据。
		if t.owners == nil {
			if deskFilter(q, i, t.body.Store, i.Title) {
				addWork(out, q.Tab, i)
			}
			continue
		}
		p := t.deskRow(i)
		p.addHistory(old, q.Tab)
		rows = append(rows, p)
	}
	return rows
}
