// 动作、字段、状态、时间及门店必须由同一份现时许可覆盖。
package directory

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// permit 独立审批只读获准的工号和到岗日，不带原件读取权限。
func (t *approvalTicket) permit(m *scopeproof.Colleague, action, node, state string) bool {
	if m == nil || m.Person == "" || t.body.Data == nil {
		return false
	}
	// 冻结规则产生的实办人与委托人都通过本方法验权，历史经办双向回避。
	if t.owners != nil && t.ownerAction(action) && t.owners.excluded(m.Person, t.aliases) {
		return false
	}
	q := t.approvalRequest(m, action, node, state)
	// 接收只核本单目标店，原店动作权不得代替。退回接收单还须有独立退回许可。
	if node == "receive" && (action == "receive" || action == "return") {
		return t.crossStore() && t.targetPermit(m, q)
	}
	if !t.storePermit(m, q, t.body.Store) {
		return false
	}
	return t.workPermit(m, q)
}

// ownerAction 只有审批、退回、接收和复核需要排除经办链中的历史参与者。
func (t *approvalTicket) ownerAction(action string) bool {
	switch action {
	case "approve", "return", "receive", "review":
		return true
	}
	return false
}

// workPermit 同店、合拆范围及离职涉及门店须同时通过本次许可。
func (t *approvalTicket) workPermit(m *scopeproof.Colleague, q policy.Request) bool {
	return t.assignmentPermit(m, q) && t.pairScope(m, q) && t.exitSidePermit(m, q)
}

// assignmentPermit 同店共用一份许可，跨店调动必须独立核对接收店。
func (t *approvalTicket) assignmentPermit(m *scopeproof.Colleague, q policy.Request) bool {
	if t.relationMove() {
		return t.relationPermit(m, q)
	}
	// 提前结束的接收门店由目标段服务端反查，两侧都要有同一动作权限。
	if t.body.Term != nil && endAssignment(t.body.Term.Axis) {
		return t.endAssignmentPermit(m, q)
	}
	if t.body.Term == nil || t.body.Term.Target == nil {
		return true
	}
	if t.body.Term.OtherSide() == nil {
		return t.body.Term.Target.Object == t.body.Object && t.body.Term.Store == t.body.Store
	}
	if !t.crossStore() {
		return t.companyMovePermit(m, q)
	}
	return t.targetPermit(m, q)
}

// endAssignmentPermit 接收门店权限按反查门店与当前动作复核，不能借原店许可。
func (t *approvalTicket) endAssignmentPermit(m *scopeproof.Colleague, q policy.Request) bool {
	site, ok := t.endTargetSite()
	if !ok {
		return false
	}
	q.Objects = []string{site.object}
	return t.storePermit(m, q, site.store)
}

// targetPermit 接收店对象、门店编号以及本次授权必须同时一致。
func (t *approvalTicket) targetPermit(m *scopeproof.Colleague, q policy.Request) bool {
	d := t.body.Term.Target
	q.Objects = []string{d.Object}
	return t.entryStore(d.Object) == d.Store && t.storePermit(m, q, d.Store)
}

// storePermit 每一侧各有独立授权，不拼接两条不完整许可。
func (t *approvalTicket) storePermit(m *scopeproof.Colleague, q policy.Request, store string) bool {
	grants := t.storeGrants(m, q, store)
	// 调薪经办人的前后查看和填写权限必须落在同一份授权上。
	if t.salaryMove() && q.Action == "pay_change" {
		return salaryWriter(q, grants)
	}
	if !policy.Allows(q, grants) {
		return false
	}
	// 同单换单位或币种，换岗与调薪两份完整资格须同时具备。
	if salary, ok := t.transferSalaryRequest(q); ok {
		return salaryAllowed(salary, t.storeGrants(m, salary, store))
	}
	return true
}

// transferSalaryRequest 门店和两家公司共用同一套工资用途，接收及执行人不读金额。
func (t *approvalTicket) transferSalaryRequest(q policy.Request) (policy.Request, bool) {
	if t.body.Payroll == nil || !t.body.Payroll.NewAmount || !t.salaryAction(q.Action) {
		return policy.Request{}, false
	}
	q.Fields = map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "read"}
	if q.Action == "transfer" || q.Action == "relation_change" {
		q.Action = "entry"
	}
	salaryFields(&q)
	return q, true
}

// salaryAllowed 经办的读写须来自同一条授权，终审则须能读前后两项。
func salaryAllowed(q policy.Request, grants []policy.Grant) bool {
	if q.Action == "pay_change" {
		return salaryWriter(q, grants)
	}
	return policy.Allows(q, grants)
}

// storeGrants 按当前店和动作提取独立授权，配置核对和单据办理均不得跨店拼接。
func (t *approvalTicket) storeGrants(m *scopeproof.Colleague, q policy.Request, store string) []policy.Grant {
	node := q.Node
	items := t.personnelCatalog()
	var grants []policy.Grant
	for _, row := range m.Rows {
		it, ok := items[row.ItemID]
		if !ok || it.Action != q.Action || row.ObjectID != q.Objects[0] || row.Kind != "STORE" || row.Key != store || row.Group != "" {
			continue
		}
		p, err := scopecatalog.NormalizeProfile(it.Profile)
		// 原始许可已由 TeamAt 批量排除明确拒绝。
		if err == nil && p.Node == node {
			grants = append(grants, approvalGrant(q, p, row))
		}
	}
	return grants
}

// approvalAllowed 按签发时的期限、动作和字段用途构造一份完整许可。
func approvalAllowed(q policy.Request, p scopecatalog.Profile, row scopeproof.Row) bool {
	return policy.Allows(q, []policy.Grant{approvalGrant(q, p, row)})
}

// approvalGrant 保留同一份许可的范围、时效、流程和字段用途，原件另验当前资料版。
func approvalGrant(q policy.Request, p scopecatalog.Profile, row scopeproof.Row) policy.Grant {
	return policy.Grant{Tenant: q.Tenant, Book: row.BookID, Member: q.Member, From: q.At, Until: row.Until, First: row.First, Last: row.Last,
		Enabled: true, Menu: q.Menu, Action: q.Action, Flow: p.Flow, Node: p.Node, State: p.States, Fields: p.Fields, Ceiling: q.Objects, Objects: q.Objects}
}

// approvalRequest 核对审批或原经办授权的实际使用目的。
func (t *approvalTicket) approvalRequest(m *scopeproof.Colleague, action, node, state string) policy.Request {
	q := t.approvalBaseRequest(m, action, node, state)
	if action == "entry" {
		q.Flow = "submit"
		q.Fields = map[string]string{"name": "write", "staffNo": "write"}
	}
	// 接收、处置、例外退回与双人取消分别使用确认用途的独立授权。
	switch action {
	case "receive", "recover", "exception_return", "execute", "terminate", "takeover", "cancel", "cancel_confirm":
		q.Flow = "confirm"
	}
	q.Maker = t.body.Owner
	// 已批准的到岗查验按员工本人回避。原经办兼任查验须另有权限及本人亲验凭据。
	if t.owners != nil && (action == "execute" && t.body.Term == nil || action == "cancel" || action == "cancel_confirm") {
		q.Maker = t.partyRoot(t.owners.docket.SubjectKey)
		q.Actor = t.partyRoot(m.Person)
	}
	if t.body.Profile != nil {
		t.profileRequest(&q)
	}
	t.reviewFields(&q)
	return q
}

// approvalBaseRequest 固定本次真实成员、门店与通用查看字段，不接受页面角色或对象。
func (t *approvalTicket) approvalBaseRequest(m *scopeproof.Colleague, action, node, state string) policy.Request {
	return policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now, Date: t.approvalDate(),
		Menu: "personnel", Action: action, Flow: action, Node: node, State: state, Actor: m.Person, Objects: []string{t.body.Object},
		Fields: map[string]string{"staffNo": "read", "arrivalDate": "read"}}
}

// profileRequest 资料更正经办和终审分别核动作与原件，不沿入职字段授权。
func (t *approvalTicket) profileRequest(q *policy.Request) {
	field := t.body.Profile.Field
	if q.Action == "entry" {
		q.Action, q.Flow, q.Node, q.State = "identity_edit", "submit", "submit", "ACTIVE"
		q.Fields = profileEditFields(field)
		return
	}
	if q.Action == "approve" {
		q.Fields = profileReadFields(field)
	}
}

// reviewFields 在通用字段上按冻结的业务用途选取专属审批动作。
func (t *approvalTicket) reviewFields(q *policy.Request) {
	if t.body.Term != nil {
		t.termFields(q)
	}
	// 历史采用与入职字段相同，审批授权各自独立。
	if t.body.History != nil && q.Action == "approve" {
		q.Action = "history_approve"
	}
}

// canAct 只有原经办人能递交或重送，审批、撤回、受阻处置分别核权。
func (t *approvalTicket) canAct(action string) bool {
	actor := workActor(t.me)
	if action == "SUBMIT" || action == "REVISE" {
		if t.body.Handover {
			return false
		}
		if t.owners != nil && t.owners.docket.Kind == "ENTRY_DATE" && action == "SUBMIT" {
			return actor == t.Value.Owner && (t.permit(t.me, "entry", "submit", "DRAFT") || t.rescheduleArrivalPermit())
		}
		return actor == t.Value.Owner && t.permit(t.me, "entry", "submit", "DRAFT")
	}
	// 撤回只允许原提交人办理。
	if action == "WITHDRAW" {
		return actor == t.Value.Submitter && t.permit(t.me, "withdraw", "approve", t.Value.State)
	}
	if t.fixed == nil || t.Value.Step < 1 || int(t.Value.Step) > len(t.fixed.rule.Nodes) {
		return false
	}
	return t.canHandle(action, t.fixed.rule.Nodes[t.Value.Step-1])
}

// canHandle 下一个动作受原指派、核准节点和独立处置权限限制。
func (t *approvalTicket) canHandle(action string, node flow.Node) bool {
	actor := workActor(t.me)
	if t.pool != nil {
		return t.canHandlePool(action, node)
	}
	// 退回也要保留原审批资格且有独立的退回许可。
	switch action {
	case "APPROVE", "RETURN":
		return actor == t.Value.Assignee && t.permit(t.me, node.Action, node.Code, "PENDING") && (action != "RETURN" || t.permit(t.me, "return", node.Code, "PENDING"))
	case "SUSPEND", "REASSIGN":
		return t.independentHandler(actor) && t.permit(t.me, "recover", node.Code, t.Value.State)
	case "EXCEPTION_RETURN":
		return t.independentHandler(actor) && t.permit(t.me, "exception_return", node.Code, "BLOCKED")
	}
	return false
}

// independentHandler 例外退回也不能由原申请人的其他账号办理。
func (t *approvalTicket) independentHandler(actor flow.Actor) bool {
	r := flow.Resolution{TenantID: t.Actor.TenantID, BookID: t.Actor.BookID, BusinessCode: "PER", ScopeKey: t.body.Object,
		NodeCode: "exception_return", OwnerKey: t.body.Owner, SubmitterKey: t.body.Owner, At: t.Now,
		Candidates: []flow.Candidate{{Principal: actor, Assignee: actor, PrincipalAllowed: true, AssigneeAllowed: true}}}
	aliases, err := t.routeAliases()
	if err != nil {
		return false
	}
	_, err = per.IndependentResolution(r, aliases)
	return err == nil
}

// salaryAction 只在换岗或变更类型的经办及最终批准时追加金额用途。
func (t *approvalTicket) salaryAction(action string) bool {
	if t.relationMove() {
		return action == "relation_change" || action == "term_approve"
	}
	return action == "transfer" || action == "transfer_approve"
}
