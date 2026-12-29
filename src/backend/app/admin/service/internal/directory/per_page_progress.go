// 门店列表和工作台都只向统一进度投影提供已核实的原始事实。
package directory

import (
	"fmt"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/per"
	"google.golang.org/protobuf/proto"
)

// initRow 关联改期仍按原单编号定位。
func (p *pageTicket) initRow() {
	i, d, t := p.item, p.doc, p.t
	p.row = &api.PersonnelPageRow{CaseId: fmt.Sprint(d.CaseID), DocketId: fmt.Sprint(d.ID), DocketVersion: fmt.Sprint(d.Version),
		RevisionId: fmt.Sprint(t.row.ID), RevisionNo: fmt.Sprint(i.Revision), Version: fmt.Sprint(i.Version), Generation: fmt.Sprint(i.Generation), ExecutionVersion: fmt.Sprint(i.ExecutionVersion)}
	p.facts = per.DeskCase{Tenant: d.TenantID, Business: "PER", Kind: d.Kind, Subject: t.partyRoot(d.SubjectKey), Stage: p.pageStage(), ByHR: d.FillMode == "PROXY", Unknown: i.Execution == "CHECKING"}
	p.access = deskAccess(t, i)
	// 现经办身份被回收后仍允许具备接手权的人查找。
	m := t.team.Members[uint32(d.OwnerMember)]
	p.facts.Transfer = m == nil || m.BindingID != d.OwnerBindingID || !t.permit(m, "entry", "submit", "DRAFT")
	if m != nil && m.BindingID == d.OwnerBindingID {
		p.row.Owner = proto.String(m.Name)
	}
	p.poolFacts()
	p.draftLocation()
	p.pageDates()
}

// poolFacts 根据本次实时复验后的候选池标记审批状态。
func (p *pageTicket) poolFacts() {
	t := p.t
	if t.pool != nil && t.pool.task != nil {
		p.facts.Pool.Checked = true
		if t.pool.live {
			p.facts.Pool.Live = 1
		}
		if t.pool.fresh {
			p.facts.Pool.New = 1
		}
	}
}

// pageStage 审批以后按指令结果区分批准、待办、受阻和已执行。
func (p *pageTicket) pageStage() string {
	switch p.item.Execution {
	case "APPLIED":
		return "APPLIED"
	case "TERMINATED", "CANCELLED":
		return "CANCELLED"
	case "BLOCKED":
		return "FAILED"
	}
	// 改期未落实与原入职执行失败分开。
	return docketPageStage(p.doc.Stage)
}

// docketPageStage 没有执行结论时只使用登记的实际阶段。
func docketPageStage(stage string) string {
	switch stage {
	case "SUBMIT":
		return "DRAFT"
	case "APPROVED":
		return "READY"
	case "COMPLETED":
		return "APPLIED"
	case "TERMINATED", "VOID":
		return "CANCELLED"
		// 改期保留原单归属。
	case data.DateApproved:
		return "ARRIVAL"
	case data.DateApproving:
		return "PENDING"
	case data.DateBlocked:
		return "DATE_FAILED"
	}
	return stage
}

// pageDates 离职最后工作日不等于指令次日的生效日期。
func (p *pageTicket) pageDates() {
	if p.t.entryPlanDay != "" {
		p.row.EffectiveOn = p.t.entryPlanDay
	} else if p.doc.EffectiveOn != nil {
		p.row.EffectiveOn = p.doc.EffectiveOn.Format(time.DateOnly)
	} else if p.doc.Kind == "ENTRY" {
		// 尚未登记生效日的入职单沿用当前获权修订的计划日期，与跨账套冲突提示一致。
		p.row.EffectiveOn = p.item.EffectiveOn
	}
	if term := p.t.body.Term; term != nil {
		p.row.EffectiveOn = term.Day
		if p.doc.Kind == "MOVE" {
			p.row.MoveType = proto.String(p.t.body.moveLabel())
		}
		if p.doc.Kind == "EXIT" {
			p.row.EffectiveOn = term.Last
		}
	}
	p.pageStores()
}

// pageStores 只装载授权侧的门店和岗位。
func (p *pageTicket) pageStores() {
	if p.home && p.read("store") {
		p.keys.Store = p.t.body.Store
		if p.doc.Kind == "EXIT" && p.read("company") {
			p.keys.Company = p.doc.CompanyKey
		}
	}
	// 接收方仅在其本身通过门店授权后可见。
	if p.other && p.t.body.Term != nil && p.t.body.Term.Target != nil {
		v := p.t.body.Term.Target
		if p.readOther("store") {
			p.target.Store = v.Store
		}
		if p.readOther("position") {
			p.target.Position = v.Position
		}
	}
}

// read 缺少当前资料版时不返回字段。
func (p *pageTicket) read(key string) bool {
	if !p.home && p.other {
		return p.readOther(key)
	}
	return p.duty != "takeover" && p.t.pool != nil && p.t.pool.fields.Matrix.Allows(p.duty, key, false)
}

// readOther 不能用原门店资料版代替另一侧的字段授权。
func (p *pageTicket) readOther(key string) bool {
	return p.other && p.t.pool != nil && p.t.pool.receiving.Allows(p.duty, key, false)
}

// progress 一次判定同时决定件数、逐条进度、等待人和可操作项。
func (p *pageTicket) progress() bool {
	p.authorizeActions()
	progress, ok := p.facts.Progress(p.access)
	if !ok || p.duty == "takeover" && !slices.Contains(progress.Actions, "TAKE_OVER") {
		return false
	}
	r := p.row
	r.Progress, r.Tab, r.Waiting, r.Situation = progress.Label, progress.Tab, progress.Waiting, progress.Next
	if progress.Fill != "" && p.read("confirmation") {
		r.FilledBy = proto.String(progress.Fill)
	}
	// 统一进度已取实际授权交集。
	r.Actions = progress.Actions
	if !slices.Contains(r.Actions, "VIEW") {
		r.Actions = append(r.Actions, "VIEW")
	}
	p.currentActions()
	p.verifyArrivalButton()
	if p.canWitness() {
		r.Actions = append(r.Actions, "WITNESS")
	}
	return true
}

// currentActions 以当前工作流实时授权为准。
func (p *pageTicket) currentActions() {
	r := p.row
	if p.doc.Kind != "ENTRY" {
		if r.Progress == "审批卡住" {
			r.Tab = r.Progress
		}
		p.draftActions()
		if p.lockedMove && p.canCheckMove("BLOCK") {
			r.Actions = append(r.Actions, "BLOCK")
		}
	}
	// 处置与撤回沿用当前任务实时授权，关联改期时不重复发起。
	if p.doc.Kind == "EXIT" {
		p.exitActions()
	}
	if p.item.State == "PENDING" || p.item.State == "BLOCKED" {
		r.Actions = append([]string{"VIEW"}, p.item.Actions...)
	}
}

// authorizeActions 将工作流动作对应到统一进度的按钮名。
func (p *pageTicket) authorizeActions() {
	t, i := p.t, p.item
	a := &p.access
	if p.doc.Kind == "ENTRY" {
		p.entryExtraActions()
	}
	if p.facts.Transfer && p.mayTransfer() {
		a.Allowed = append(a.Allowed, "TAKE_OVER")
	}
	// 送审另验当版资料和候选。
	if i.Mine && (t.canAct("SUBMIT") || p.doc.Kind == "ENTRY" && t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT")) && i.State == "DRAFT" {
		if p.doc.Kind == "ENTRY" {
			p.entryEdits()
		} else {
			a.Allowed = append(a.Allowed, "EDIT")
		}
		if p.canPageSubmit() {
			a.Allowed = append(a.Allowed, "SUBMIT")
		}
	}
	p.executionButtons()
}

// executionButtons 执行指令必须与本修订一致。
func (p *pageTicket) executionButtons() {
	t, i, a := p.t, p.item, &p.access
	if t.execution == nil || i.State != "APPROVED" {
		return
	}
	e, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil || !t.validInstruction(e) {
		return
	}
	if slices.Contains(i.Actions, "RESTORE") {
		a.Allowed = append(a.Allowed, "CONTINUE")
	}
	// 报到与异动使用不同执行动作。
	if p.doc.Kind == "ENTRY" {
		p.entryArrival(&entryExecution{approvalTicket: t, current: e})
		return
	}
	p.moveButtons()
}

// moveButtons 映射工作台的异动生效与撤销动作。
func (p *pageTicket) moveButtons() {
	i, a := p.item, &p.access
	if !p.lockedMove && slices.Contains(i.Actions, "DISPATCH") {
		a.Allowed = append(a.Allowed, "APPLY")
	}
	if p.waitingCancel != nil {
		if p.cancelConfirm() {
			a.Allowed = append(a.Allowed, "CONFIRM_CANCEL")
		}
		return
	}
	if slices.Contains(i.Actions, "CANCEL") {
		a.Allowed = append(a.Allowed, "REQUEST_CANCEL")
	}
}

// entryEdits 编辑原单和代录资格独立。
func (p *pageTicket) entryEdits() {
	a := &p.access
	a.Allowed = append(a.Allowed, "EDIT", "DELETE", "CANCEL")
	if p.t.canEditJob(p.doc) {
		a.Allowed = append(a.Allowed, "EDIT_JOB")
	}
	if p.read("verification") && p.t.handlerPermit(p.t.me, "verify", p.t.verificationStep(p.doc)) {
		a.Allowed = append(a.Allowed, "VERIFY", "RETURN_FIELDS")
	}
	if p.proxyPermit() {
		a.Allowed = append(a.Allowed, "BY_HR", "BY_SELF", "ENTER", "EDIT_PROXY")
	}
}

// proxyPermit 核对当版目录与实际门店范围。
func (p *pageTicket) proxyPermit() bool {
	t := p.t
	q := t.approvalBaseRequest(t.me, "proxyFill", "", p.doc.Stage)
	q.Flow = ""
	q.Fields = map[string]string{"name": "write"}
	return p.read("name") && t.storePermit(t.me, q, t.body.Store)
}

// entryArrival 只使用本批查明的报到事实，避免逐行核查资料。
func (p *pageTicket) entryArrival(e *entryExecution) {
	if !data.ArrivalWindow(p.doc.Stage, "REPORT") || p.linked || e.current.State != "READY" || e.current.AttemptNo != 0 {
		return
	}
	a := &p.access
	if p.item.Mine {
		a.Allowed = append(a.Allowed, "CHANGE_PLAN")
	}
	p.inspectButtons(e)
	p.absenceButton(e)
}

// inspectButtons 报到和按实改期使用两项授权。
func (p *pageTicket) inspectButtons(e *entryExecution) {
	a := &p.access
	if e.entryOperator("DISPATCH") {
		a.Allowed = append(a.Allowed, "MISMATCH")
		if !p.facts.ByHR || p.facts.Response == "CONFIRMED" || p.facts.Response == "WITNESSED" {
			// 提前来的可查验并按实改期，按计划办理须等当前计划日。
			if e.rescheduleArrivalPermit() {
				a.Allowed = append(a.Allowed, "ACTUAL_DATE", "CHANGE_PLAN")
			}
			if e.entryDue() {
				a.Allowed = append(a.Allowed, "ARRIVED")
			}
		}
	}
}

// absenceButton 已报到不能释放原单。
func (p *pageTicket) absenceButton(e *entryExecution) {
	a := &p.access
	if !p.absenceBlocked && data.ArrivalWindow(p.doc.Stage, "NO_SHOW") && p.doc.EmploymentID == nil && e.entryOperator("NO_SHOW") {
		a.Allowed = append(a.Allowed, "NO_SHOW")
	}
}

// exitConfirm 用独立确认资格核对授权，不调用逐单读取原因的副作用。
func (p *pageTicket) exitConfirm() bool {
	_, ok := (&entryExecution{approvalTicket: p.t}).confirmExitGrant()
	return ok
}

// exitActions 按当前截止日决定允许申请的关联操作。
func (p *pageTicket) exitActions() {
	p.exitProgress()
	if p.linked || p.facts.Unknown {
		return
	}
	t, r := p.t, p.row
	if r.Tab == "已离职" && p.currentExit() && t.authorizedExit(workActor(t.me), "RESTORE_EXIT") {
		r.Actions = append(r.Actions, "RESTORE_EXIT")
	}
	if r.Tab != "待离职" {
		return
	}
	// 超过截止日才显示确认。
	if r.EffectiveOn < r.GetBusinessDay() {
		r.Situation = "已过最后工作日，待确认"
		if p.exitConfirm() {
			r.Actions = append(r.Actions, "CONFIRM_EXIT")
		}
		return
	}
	p.exitChanges()
}

// exitChanges 截止日之前才允许调整安排。
func (p *pageTicket) exitChanges() {
	t, r := p.t, p.row
	for _, action := range []string{"RESCHEDULE_EXIT", "CANCEL_EXIT"} {
		if t.authorizedExit(workActor(t.me), action) {
			r.Actions = append(r.Actions, action)
		}
	}
}

// canPageSubmit 候选及资料核验均来自本次批量装配，不逐单签发预览。
func (p *pageTicket) canPageSubmit() bool {
	t := p.t
	if t.pool == nil || p.facts.NameReview || p.doc.Kind == "ENTRY" && (p.doc.Stage != "VERIFY" || !p.verified) {
		return false
	}
	return t.hasPageApprover()
}

// hasPageApprover 候选试算不占用原单的正式选规和派单状态。
func (source *approvalTicket) hasPageApprover() bool {
	if source.pool == nil {
		return false
	}
	t, pool := *source, *source.pool
	t.fixed, t.pool = nil, &pool
	if t.selectRule() != nil || t.approvalInputValid() != nil {
		return false
	}
	nodes, err := flow.PersonnelNodes(t.row.FormKey, t.fixed.rule.Nodes, t.crossStore())
	if err != nil {
		return false
	}
	// 按实际门店决定是否还需要接收步骤。
	t.useNodes(nodes)
	return t.preparePool() == nil && t.pool.plan.CanSubmit(t.Value, workActor(t.me))
}

// draftActions 删除复用编辑时的原单范围、当前经办和实际原单版本校验。
func (p *pageTicket) draftActions() {
	if p.item.State != "DRAFT" {
		return
	}
	r := p.row
	q := &api.PageRevisionRequest{RevisionId: r.RevisionId, RevisionNo: r.RevisionNo, ExpectedVersion: r.Version}
	check := pageRevision{approvalTicket: p.t, q: q}
	if check.currentPage() == nil && check.advance("VOID") == nil {
		r.Actions = append(r.Actions, "DELETE")
	}
}
