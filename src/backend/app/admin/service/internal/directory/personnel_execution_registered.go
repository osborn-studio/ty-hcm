// 已登记原单保留平台批准、执行和投递流程，只扩展人事查验及分代证据。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// instructApproved 只在原终审事务内追加第一代，不另建审批或执行。
func (t *approvalTicket) instructApproved() error {
	if t.owners == nil || t.Value.State != "APPROVED" || t.execution == nil {
		return nil
	}
	if t.row.BusinessDate == nil {
		return ErrConflict
	}
	r := perstore.ExecutionRecord{Docket: t.owners.docket, Row: t.execution}
	return r.OpenInstruction(t.ctx, t.Tx, *t.row.BusinessDate, t.approvedInstruction())
}

// approvedInstruction 对照批准行、业务、原执行与实际生效日，不把新经办当成原提交者。
func (t *approvalTicket) approvedInstruction() string {
	d, e := t.owners.docket, t.execution
	return orgDigest(d.RootCaseID, d.CaseID, d.Kind, d.SubjectKey, d.CompanyKey, d.OrgID, d.OtherOrgID,
		t.row.ID, t.Value.Frozen, e.ID, e.InstructionKey, e.HandlerCode, e.InputDigest, t.row.BusinessDate)
}

// registeredOperator 真实执行另验操作权，已办同键只回读原许可范围。
func (t *entryExecution) registeredOperator(action string) bool {
	if t.formerHandler(workActor(t.me)) {
		return false
	}
	state := t.registeredState(action)
	switch action {
	case "CANCEL":
		return t.permit(t.me, "cancel", "execute", state)
	case "CONFIRM_CANCEL":
		return t.permit(t.me, "cancel_confirm", "execute", state)
	case "TERMINATE":
		return t.permit(t.me, "terminate", "execute", state)
	// 本次提交人确认生效时另核专项授权。
	case "DISPATCH":
		return t.dispatchPermit(state)
	case "CHECK", "RESTORE", "BLOCK", "NO_SHOW":
		return t.permit(t.me, "execute", "execute", state)
	}
	return false
}

// arrivalPermit 待到岗首次确认由同一份门店授权覆盖执行和本单必看资料。
func (t *entryExecution) arrivalPermit() bool { return t.arrivalPermitFor(t.me) }

// arrivalPermitFor 续办时重新核查原查验人当前的完整授权。
func (t *approvalTicket) arrivalPermitFor(m *scopeproof.Colleague) bool {
	if m == nil || m.Person == "" || t.body.Data == nil {
		return false
	}
	q := t.approvalRequest(m, "execute", "execute", "READY")
	doc := *t.owners.docket
	doc.Stage = "ARRIVAL"
	for key, use := range docketStep(&doc).reads() {
		q.Fields[key] = use
	}
	return t.storePermit(m, q, t.body.Store)
}

// handlerParty 已登记异动和离职均按员工本人及历任经办链核实，入职另验到岗资格。
func (t *entryExecution) handlerParty(key string) bool {
	kind := t.business()
	return (kind == "MOVE" || kind == "TRANSFER" || kind == "EXIT") && t.owners.excluded(key, t.aliases)
}

// formerHandler 接管重送后的历任经办不得再处置本单，关联子单的办理人不算原单前经办。
func (t *entryExecution) formerHandler(a flow.Actor) bool {
	if t.owners == nil || t.owners.docket.OwnerEpoch <= 1 || !t.handlerParty(a.PersonKey) {
		return false
	}
	current, ok := t.currentHandler()
	return !ok || a != current || a != t.Value.Owner
}

// dispatchPermit 现经办确认异动或离职时回避员工本人，仍须有执行权和涉及门店的范围。
func (t *entryExecution) dispatchPermit(state string) bool {
	// 首次到岗必须由同一份授权覆盖必看资料。回查不重新开放原件。
	if t.owners.docket.Kind == "ENTRY" && t.current.State == "READY" && t.current.AttemptNo == 0 && data.ArrivalWindow(t.owners.docket.Stage, "REPORT") {
		return t.arrivalPermit()
	}
	if t.me == nil || !t.handlerParty(t.me.Person) {
		return t.permit(t.me, "execute", "execute", state)
	}
	// 公共入口已核实本次经办身份，确认仍须有专项执行权及两侧范围。
	q := t.approvalRequest(t.me, "execute", "execute", state)
	q.Actor, q.Maker = t.partyRoot(t.me.Person), t.partyRoot(t.owners.docket.SubjectKey)
	return t.storePermit(t.me, q, t.body.Store) && t.assignmentPermit(t.me, q)
}

// registeredState 终态按原操作所在节点复核，异常终止的签署只来自受阻节点。
func (t *entryExecution) registeredState(action string) string {
	state := t.current.State
	if state == "TERMINATED" && action == "TERMINATE" {
		return "BLOCKED"
	}
	if state == "APPLIED" || state == "TERMINATED" {
		return "READY"
	}
	return state
}

// loadRegistered 各事务分别装配当前代，审批内容只取真正冻结的修订。
func (t *entryExecution) loadRegistered(action string) error {
	if err := t.readRegistered(); err != nil {
		return err
	}
	if err := t.guardExitExecution(action); err != nil {
		return err
	}
	// 到岗单复核锁内查验记录，离职保留独立的执行前核查。
	if err := t.loadVisit(action); err != nil {
		return err
	}
	// 先查原件和登录资格，再核实到岗确认与生效期间。
	if err := t.inspectEntry(action); err != nil {
		return err
	}
	if err := t.confirmEntry(action); err != nil {
		return err
	}
	return t.periods(action)
}

// readRegistered 当前代须与原修订、处理方和生效日期相符。
func (t *entryExecution) readRegistered() error {
	d, err := t.docket()
	if err != nil {
		return err
	}
	if d == nil || t.row.BusinessDate == nil {
		return ErrConflict
	}
	v := &perstore.ExecutionRecord{Row: t.execution, Docket: d, Actor: workActor(t.me), At: t.Now}
	if err = v.ReadInstruction(t.ctx, t.Tx); err != nil {
		return err
	}
	// 校验执行代后再核准签署人。
	t.registered = v
	if err = t.matchInstruction(); err != nil {
		return err
	}
	return t.dateOperator()
}

// matchInstruction 原代须能从冻结原单还原，禁止用其他业务的处理方。
func (t *entryExecution) matchInstruction() error {
	v := t.registered.Instruction
	if !v.DueAt.Equal(t.current.DueAt) {
		return ErrConflict
	}
	if t.business() == "" || !t.matchesDocket(t.registered.Docket) {
		return ErrConflict
	}
	if v.AmendID != nil {
		return t.matchAmended(*v.AmendID)
	}
	if v.Generation != 1 || v.BasisDigest != t.approvedInstruction() || !v.EffectiveDay.Equal(*t.row.BusinessDate) {
		return ErrConflict
	}
	return nil
}

// changeRegistered 预览锁定实际确认、原批准和当前身份，确认时从主库重查。
func (t *entryExecution) changeRegistered(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if err := t.loadRegistered(q.Action); err != nil {
		return nil, err
	}
	if q.Action != "DISPATCH" && q.Action != "CHECK" {
		return t.closureCommand(q, req, write)
	}
	return t.executeRegistered(q, req, write)
}

// executeRegistered 预览和真正的派发或回查须面对相同的批准、确认和投递状态。
func (t *entryExecution) executeRegistered(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	// 仅已签署的异动派发可在真实确认时登记新遇到的锁，预览不得写受阻。
	block := write && q.Action == "DISPATCH" && t.closing.Cause == "PER_PERIOD_LOCK" && (t.business() == "MOVE" || t.business() == "TRANSFER")
	next, err := t.registeredStep(q, block)
	if err != nil {
		return nil, err
	}
	proof := t.registeredProof(q, next)
	if t.nameRefresh != nil {
		return t.confirmNameRefresh(q, req, write, proof)
	}
	// 预览只签署本次核实的步骤。
	if !write {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if proof != q.Proof {
		return nil, ErrConflict
	}
	return t.persistRegistered(q, req, next, block)
}

// persistRegistered 锁定期只记录受阻，其他派发只写已签名的步骤。
func (t *entryExecution) persistRegistered(q *api.PersonnelApprovalAction, req flow.Request, next flow.Execution, block bool) (*api.PersonnelApprovalReceipt, error) {
	if block {
		return t.blockDispatch(req)
	}
	return t.writeRegistered(q, req, next)
}

// registeredProof 原批准与亲验凭据必须绑定本次实际执行的步骤。
func (t *entryExecution) registeredProof(q *api.PersonnelApprovalAction, next flow.Execution) string {
	r := t.registered
	return orgDigest(t.Guard, t.current, q.Action, q.Reason, r.Actor, r.Docket.Version, r.Instruction, r.Inspection, r.Confirmation, t.gate, t.facts, next)
}

// blockDispatch 保留原派发命令和请求号，复核旧尝试及未决取消后只登记受阻。
func (t *entryExecution) blockDispatch(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	block := &api.PersonnelApprovalAction{Action: "BLOCK"}
	if err := t.signClosure(block); err != nil {
		return nil, err
	}
	return t.commitClosure(block, req)
}

// registeredStep 未知只能核实原号，不允许再次执行或凭待核放弃。
func (t *entryExecution) registeredStep(q *api.PersonnelApprovalAction, block bool) (flow.Execution, error) {
	e := t.current
	if q.Action == "CHECK" && e.State == "CHECKING" && t.facts.Service {
		return e, nil
	}
	if q.Action != "DISPATCH" || e.State != "READY" {
		return e, ErrConflict
	}
	if t.entryIssue() != "" || t.closing.Cause != "" && !block {
		return e, t.ownerRefusal()
	}
	c := flow.Command{Action: q.Action, ExpectedVersion: e.Version, At: t.Now, Authorized: true}
	// 仅按已核准新代的生效时刻判定能否派发，原执行的冻结时刻不改写。
	if !t.amendedDue.IsZero() {
		e.DueAt = t.amendedDue
	}
	next, err := per.GateEntry(e, c, t.gate)
	next.DueAt = t.current.DueAt
	return next, err
}

// writeRegistered 先提交尝试与投递凭证，回查和重放均不得创建投递意图。
func (t *entryExecution) writeRegistered(q *api.PersonnelApprovalAction, req flow.Request, next flow.Execution) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.workSession.record(req, t.revisionRef(), "ACCEPTED")
	if err != nil {
		return nil, err
	}
	if q.Action == "CHECK" {
		return t.registeredReceipt(cmd, "CHECK")
	}
	// 取得实际投递权时，作废未决取消并留存尝试证据。
	if err = t.acceptVisit(cmd); err != nil {
		return nil, err
	}
	if _, err = t.executionEvidence(cmd, "ATTEMPT", int64(next.AttemptNo), next); err != nil {
		return nil, err
	}
	if err = t.saveEntry(cmd, next); err != nil {
		return nil, err
	}
	t.delivery = &entryDelivery{caseID: t.record.ID, command: cmd, state: next, processor: t.processor}
	return t.receipt(), nil
}

// acceptVisit 取消意图、查验确认和执行尝试同事务。回读既有确认不续签。
func (t *entryExecution) acceptVisit(cmd *ent.HcmCommand) error {
	if err := t.expireCancellations(); err != nil {
		return err
	}
	v := t.registered
	if v.Docket.Kind != "ENTRY" || v.Confirmation != nil && v.Confirmation.State == "CONFIRMED" {
		return nil
	}
	// 原始报到、本人签署和指令代已纳入预览摘要，不从请求补录。
	return t.confirmVisit(cmd)
}

// confirmVisit 改期后自动办理时将签署与已落实的修订一同留存。
func (t *entryExecution) confirmVisit(cmd *ent.HcmCommand) error {
	v := t.registered
	r, p := t.row, v.Inspection
	if p == nil || p.PriorID == nil {
		return ErrConflict
	}
	key := orgDigest(r.ID, v.Instruction.ID, p.ID, cmd.ID)
	check := t.Tx.HcmPerArrivalCheck.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).SetCaseID(r.CaseID).
		SetTryKey(key).SetArrivalID(*p.PriorID).SetInspectionID(p.ID).SetEntryExecID(t.execution.ID).SetEdition(1).
		SetState("CONFIRMED").SetBlocks([]byte("[]")).SetCommandID(cmd.ID).SetCreatedAt(t.Now)
	if t.auto != nil {
		// 原单处理尝试绑定实际改期的独立结果。
		check.SetChangeRevisionID(t.auto.revision).SetChangeExecID(t.auto.amend)
	}
	row, err := check.Save(t.ctx)
	v.Confirmation = row
	return err
}

// executionEvidence 仅保存批准摘要、当次身份、关联确认和本次实际结果。
func (t *entryExecution) executionEvidence(cmd *ent.HcmCommand, kind string, edition int64, detail any) (*ent.HcmPerEvidence, error) {
	v := t.registered
	basis := map[string]any{"instruction": v.Instruction.ID, "generation": v.Instruction.Generation, "input": v.Instruction.InputDigest,
		"revision": t.row.ID, "version": t.current.Version, "state": t.current.State, "result": detail}
	if v.Inspection != nil {
		basis["inspection"] = v.Inspection.ID
	}
	if v.Confirmation != nil {
		basis["confirmation"] = v.Confirmation.ID
	}
	// 独立终止仅引用原始核实记录，不复制出勤或说明明文。
	if kind == "CLOSE" && t.stop != nil {
		basis["stop"] = t.stop.references()
	}
	ev := perstore.ExecutionEvidence{Kind: kind, Edition: edition, Digest: orgDigest(basis), Basis: basis}
	return v.Evidence(t.ctx, t.Tx, cmd, ev)
}
