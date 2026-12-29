// 原单受理使用同一企业锁。预览与确认分别从服务器取得全部依赖。
package directory

import (
	"context"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Approval 分离只读预览和实际确认，禁止草稿或组织操作进入。
func (w Workflow) Approval(ctx context.Context, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(q.GetCaseId())
	if err != nil || fmt.Sprint(id) != q.CaseId || !validExitFields(q.Action, q.ExitChange) || q.Action != "REDISPATCH" && (len(q.NameSupplements) > 0 || q.NameDocument != nil) {
		return nil, ErrInvalid
	}
	if kind := reviewActionKind(q.Action); kind != "" {
		return w.resolveReview(ctx, id, q, write)
	}
	if q.ResultOnly {
		return w.blockedResult(ctx, id, q, write)
	}
	// 受阻同名组重派不生成审批步骤，仍走人员企业锁和命令。
	if q.Action == "REDISPATCH" {
		return w.redispatchName(ctx, id, q, write)
	}
	return w.routeOwner(ctx, id, q, write)
}

// routeOwner 接手与离职替代在正式审批前校验。
func (w Workflow) routeOwner(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	// 接手只变更办理记录，不执行审批的换人重开逻辑。
	if q.Action == "TAKEOVER" {
		return w.takeover(ctx, id, q, write)
	}
	// 其他动作不能夹带接手对象。
	if q.TakeoverMemberId != 0 {
		return nil, ErrInvalid
	}
	if q.Action == "VERIFY_EXIT_REPLACEMENT" || q.Action == "EXIT_REPLACE" {
		return w.exitReplacementAction(ctx, id, q, write)
	}
	return w.routeApproval(ctx, id, q, write)
}

// routeApproval 普通审批与执行分域校验。
func (w Workflow) routeApproval(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	// 离职关联办理只接已登记的原单，不能经普通改稿路径覆盖旧批准。
	if exitAction(q.Action) {
		return w.exitAction(ctx, id, q, write)
	}
	if q.ExecutionVersion != "" {
		if !executionAction(q, write) {
			return nil, ErrInvalid
		}
		return w.executionEntry(ctx, id, q, write)
	}
	// 无执行版本的取消只处理已经发给员工的入职单。
	if q.Action == "CANCEL" {
		return w.cancelIssuedEntry(ctx, id, q, write)
	}
	return w.standardApproval(ctx, id, q, write)
}

// validExitFields 只接受真实的新末日或明确的更正撤销，旧动作连空对象也不能带。
func validExitFields(action string, change *api.PersonnelExitChange) bool {
	if action != "RESCHEDULE_EXIT" && action != "RESTORE_EXIT" {
		return change == nil
	}
	// 更正撤销时不指定末日。
	if change.GetRevoke() {
		return action == "RESTORE_EXIT" && change.LastDay == ""
	}
	_, err := per.BusinessPeriod(change.GetLastDay(), change.GetLastDay())
	return err == nil
}

// standardApproval 执行以外的动作保持原审批边界。
func (w Workflow) standardApproval(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if !validApproval(q, write) {
		return nil, ErrInvalid
	}
	if err := w.prepareProfileNames(ctx, id, q); err != nil {
		return nil, err
	}
	return w.approvalChange(ctx, id, q, write)
}

// approvalChange 审批操作不得借用执行版本。
func (w Workflow) approvalChange(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	var out *api.PersonnelApprovalReceipt
	var auto *dateContinuation
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		t, err := x.oneDateApproval(id)
		if err != nil {
			return err
		}
		// 切换前已作出的旧决定可按原号回查，预览和无冻结依据的请求仍停用。
		restricted := w.restrictLegacy(t, q.Action)
		if restricted && !t.legacyApprovalLookup(q, write) {
			return t.legacyActor(q.Action)
		}
		out, err = t.respondAction(q, write, restricted)
		auto = t.auto
		return err
	})
	// 仅已成功提交的改期才继续后续处理。
	if err == nil && auto != nil {
		err = w.continueDate(ctx, auto)
	}
	return out, err
}

// respondAction 离职补核沿用原单边界，其他动作按冻结依据区分新旧回查。
func (t *approvalTicket) respondAction(q *api.PersonnelApprovalAction, write, restricted bool) (*api.PersonnelApprovalReceipt, error) {
	if q.Action == "RECHECK_EXIT" {
		return t.recheckExitLink(q, write)
	}
	return t.respond(q, write, restricted)
}

// oneDateApproval 只允许单一可见的办理原件，未获权不回显内容。
func (x *workSession) oneDateApproval(id int64) (*approvalTicket, error) {
	rows, err := x.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, roles.ErrNotFound
	}
	return rows[0], nil
}

// legacyApprovalLookup 只回查切换前已冻结的送审、退回和批准，手动重开后沿原修订核实。
func (t *approvalTicket) legacyApprovalLookup(q *api.PersonnelApprovalAction, write bool) bool {
	if !write || !slices.Contains([]string{"SUBMIT", "APPROVE", "RETURN"}, q.Action) {
		return false
	}
	return t.row.FlowRuleID != nil || t.previousDocket(q)
}

// validApproval 预览不受理也不允许预先指定凭据。
func validApproval(q *api.PersonnelApprovalAction, write bool) bool {
	if !slices.Contains([]string{"SUBMIT", "APPROVE", "RETURN", "WITHDRAW", "REVISE", "SUSPEND", "REASSIGN", "REDISPATCH", "EXCEPTION_RETURN", "RECHECK_EXIT"}, q.Action) {
		return false
	}
	reason := q.Action == "RETURN" || q.Action == "EXCEPTION_RETURN"
	if q.Action != "REASSIGN" && reason != (q.Reason != "") || q.Generation < 0 || q.ExpectedVersion == "" || q.RevisionNo == "" {
		return false
	}
	if write {
		return validKey(q.RequestId) && len(q.Proof) == 64
	}
	return q.RequestId == "" && q.Proof == ""
}

// respond 重试必须属于原身份，同一请求号不得更换操作内容。
func (t *approvalTicket) respond(q *api.PersonnelApprovalAction, write, restricted bool) (*api.PersonnelApprovalReceipt, error) {
	if t.me == nil || t.entryStore(t.body.Object) != t.body.Store {
		return nil, ErrForbidden
	}
	// 越过自然止日的提前结束按正式退回办理，先定动作再生成命令和摘要。
	if err := t.forcedReturn(q); err != nil {
		return nil, err
	}
	if out, ok, err := t.replayPrior(q, write); ok || err != nil {
		return out, err
	}
	return t.respondCommand(q, write, restricted)
}

// replayPrior 原单退回开新稿后，旧请求按原编号回读不能再写新稿。
func (t *approvalTicket) replayPrior(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, bool, error) {
	if !write || !t.previousDocket(q) {
		return nil, false, nil
	}
	out, err := t.replayDocket(q)
	return out, true, err
}

// respondCommand 原委托在本次会话有效后才允许受理或预览。
func (t *approvalTicket) respondCommand(q *api.PersonnelApprovalAction, write, restricted bool) (*api.PersonnelApprovalReceipt, error) {
	if err := t.selectRule(); err != nil {
		return nil, err
	}
	// 旧指派不接收重派说明，新池不允许无理由替换。
	if q.Action == "REASSIGN" && (t.pool != nil) != (q.Reason != "") {
		return nil, ErrInvalid
	}
	req, err := t.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	if write {
		return t.acceptApproval(q, req, restricted)
	}
	return t.newApproval(q, req, false)
}

// acceptApproval 先判定重复受理，避免把重发误判为迟到写入。
func (t *approvalTicket) acceptApproval(q *api.PersonnelApprovalAction, req flow.Request, restricted bool) (*api.PersonnelApprovalReceipt, error) {
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old == nil {
		// 未命中旧命令只能做原入口的权限判定，禁止执行任何审批写入。
		if restricted {
			return nil, legacyDecision(t.canAct(q.Action))
		}
		return t.newApproval(q, req, true)
	}
	if req.ActionCode == "PER_REDISPATCH" {
		if !t.canAct(q.Action) {
			return nil, ErrForbidden
		}
		return t.receipt(), nil
	}
	return t.approvalReceipt(q, old, restricted)
}

// approvalReceipt 已命中原命令时只复核证据和读权，不再要求原任务可办理。
func (t *approvalTicket) approvalReceipt(q *api.PersonnelApprovalAction, old *ent.HcmCommand, restricted bool) (*api.PersonnelApprovalReceipt, error) {
	if t.pool != nil && poolRecovery(q.Action) {
		if err := t.recoveryAuthority(q, old); err != nil {
			return nil, err
		}
		return t.receipt(), nil
	}
	if restricted && q.Action == "SUBMIT" {
		if err := t.submissionAuthority(q, old); err != nil {
			return nil, err
		}
		return t.receipt(), nil
	}
	// 非候选池任务可有同人同代的两次决定，须带原命令定位。
	if t.singleDecision(q.Action) {
		return t.pastReceipt(q, old)
	}
	return t.replayed(q)
}

// singleDecision 旧单人指派按原任务和命令还原决定，不能借用候选池的胜者凭据。
func (t *approvalTicket) singleDecision(action string) bool {
	return t.pool == nil && (action == "APPROVE" || action == "RETURN")
}

// newApproval 只接受当前可见且版本一致的原单。
func (t *approvalTicket) newApproval(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	// 读写始终基于同一原单的当前版本。
	if q.RevisionNo != fmt.Sprint(t.Value.Number) || q.ExpectedVersion != fmt.Sprint(t.Value.Version) || q.Generation != t.Value.Generation {
		return nil, ErrConflict
	}
	if !t.canAct(q.Action) {
		if t.endErr != nil {
			return nil, t.endErr
		}
		return nil, ErrForbidden
	}
	// 办理后步骤会前移，先记下本次操作的原始用途。
	if q.Action == "APPROVE" || q.Action == "RETURN" {
		if err := t.readReception(t.fixed.rule.Nodes[t.Value.Step-1].Action); err != nil {
			return nil, err
		}
	}
	// 资料更正的办理记录在建立原单时已登记，确认不再推进草稿阶段。
	if t.body.Profile == nil {
		if err := t.prepareDocket(q.Action); err != nil {
			return nil, err
		}
	}
	return t.perform(q, req, write)
}

// approvalCommand 冻结申请者账号、企业身份和绑定版本。
func (t *approvalTicket) approvalCommand(q *api.PersonnelApprovalAction) (flow.Request, error) {
	req := t.request(q.Action, q.RequestId, caseRef(t.record.ID), q)
	req.ActionCode = "PER_" + q.Action
	if v := t.pairReview; v != nil {
		// 请求只绑定逐项结论和已核清单，不持久化临时核对号码或其摘要。
		req.Digest = orgDigest(q, v.From, v.To, v.Selected, v.Items, v.Basis, v.DocumentKind, v.FromReceipt, v.ToReceipt)
	}
	actor, err := t.approvalActor(q)
	req.ActorKey = actor
	if err != nil || q.RequestId == "" || t.row.FormKey != "entry" {
		return req, err
	}
	return t.nameReplayRequest(req)
}

// replayed 受理重试只回执获权结果，绝不重复派单。
func (t *approvalTicket) replayed(q *api.PersonnelApprovalAction) (*api.PersonnelApprovalReceipt, error) {
	if t.pool != nil && (q.Action == "APPROVE" || q.Action == "RETURN") {
		if t.pool.replay == nil {
			return nil, ErrForbidden
		}
		return t.nodeReceipt(t.pool.replay.NodeCode)
	}
	// 接手之后按当前办理身份限制回查。
	if t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT") {
		return t.receipt(), nil
	}
	if t.canAct(q.Action) {
		return t.receipt(), nil
	}
	if t.endErr != nil {
		return nil, t.endErr
	}
	return nil, ErrForbidden
}

// performNumber 资料更正不派工号，其余原单核实旧号归属和实时余量。
func (t *approvalTicket) performNumber() error {
	if t.body.Profile != nil {
		return nil
	}
	return t.numberFinding()
}

// verifyMaterials 同时核实工号归属和合拆原件，预览不确认核看回执。
func (t *approvalTicket) verifyMaterials(action string, write bool) error {
	if err := t.performNumber(); err != nil {
		return err
	}
	return t.reviewPair(action, write)
}

// perform 比对冻结摘要后才允许条件更新、预占及派单。
func (t *approvalTicket) perform(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	move, err := t.docketMove(q)
	if err != nil {
		return nil, err
	}
	if t.nameRetry {
		return t.answerRedispatch(q, write)
	}
	// 同单核实目标公司的旧号归属和实时余量，并核对合拆原件，资料更正不派工号。
	if err = t.verifyMaterials(q.Action, write); err != nil {
		return nil, err
	}
	t.bindApprovalProof()
	return t.confirmMove(q, req, move, write)
}

// confirmMove 补核和办理只确认其中一项，两者签名不可互用。
func (t *approvalTicket) confirmMove(q *api.PersonnelApprovalAction, req flow.Request, move per.ApprovalMove, write bool) (*api.PersonnelApprovalReceipt, error) {
	if t.nameRefresh != nil {
		return t.confirmNameRefresh(q, req, write, t.proof)
	}
	if !write {
		return t.previewReceipt(), nil
	}
	// 改期子单与原审批共用送审落库，其他动作保持原路径。
	if q.Action == "SUBMIT" {
		return t.submitLocked(move, q, req)
	}
	return t.commitLocked(move, q, req)
}

// bindApprovalProof 核对本单的资料版本和接收人实际可见内容，不改变旧单原有凭据。
func (t *approvalTicket) bindApprovalProof() {
	if v := t.exitReview; v != nil {
		t.proof = orgDigest(t.proof, v.cut, v.current, v.dates, v.link, v.recovery, v.cutReceipt, v.restore, v.checkedID)
	}
	// 每次都从本次基础摘要重新并入，预览后复用票据也不会自我叠加。
	base := t.proof
	if t.docketBasis != nil {
		base = orgDigest(base, t.docketBasis)
	}
	if t.receiving != nil {
		base = orgDigest(base, t.receiving)
	}
	t.proof = base
}

// finishApproval 原事件和新办理进度同事务落账。
func (t *approvalTicket) finishApproval(req flow.Request, before int64) (*api.PersonnelApprovalReceipt, error) {
	c, err := t.logApproval(req, before)
	if err != nil {
		return nil, err
	}
	// 资料更正在同一批准命令内采用，不建立入职执行。
	if t.body.Profile != nil {
		if err = t.finishProfile(c); err != nil {
			return nil, err
		}
		return t.receipt(), nil
	}
	// 终审先由 readyEntry 建立唯一执行，再关联人事有效代。
	if t.body.ExitLink != nil {
		return t.receipt(), nil
	}
	if err = t.instructApproved(); err != nil {
		return nil, err
	}
	// 已批改期在同一事务内落实新日或登记受阻。
	if err := t.applyDateApproved(); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}

// receipt 不显示原件、私有存储键和审批人的账号。
func (t *approvalTicket) receipt() *api.PersonnelApprovalReceipt {
	v, r := t.Value, t.row
	out := &api.PersonnelApprovalReceipt{CaseId: fmt.Sprint(r.CaseID), RevisionId: fmt.Sprint(r.ID), RevisionNo: fmt.Sprint(v.Number),
		Version: fmt.Sprint(v.Version), Generation: v.Generation, State: v.State, AcceptNo: valueOf(r.AcceptNo), SegmentNo: t.body.Segment}
	if t.receiving != nil {
		out.SegmentNo = ""
		out.Data = t.receiving
		return out
	}
	t.termReceipt(out)
	if t.execution != nil {
		out.Execution = t.execution.State
		out.ExecutionVersion, out.Issue = fmt.Sprint(t.execution.Version), valueOf(t.execution.IssueCode)
	}
	return out
}

// logApproval 业务行、受理与事件必须同事务生效。
func (t *approvalTicket) logApproval(req flow.Request, before int64) (*ent.HcmCommand, error) {
	c, err := t.approvalCommandRow(req)
	if err != nil {
		return nil, err
	}
	if err = t.docketParticipation(c); err != nil {
		return nil, err
	}
	// 核准必须能在同一命令下查到参与记录才可冻结。
	if err = t.freezePair(c); err != nil {
		return nil, err
	}
	// 记录本次动作而非原单批准。
	_, err = t.log(c, caseRef(t.record.ID), workLog{Revision: t.Value.Number, Before: before, After: t.Value.Version, Receipt: t.Value.State, ReasonDigest: orgDigest(t.Value.Reason)})
	if err != nil {
		return nil, err
	}
	return t.finishApprovalDocket(c)
}

// finishApprovalDocket 离职关联单独结转，改期与普通办理仍更新原登记。
func (t *approvalTicket) finishApprovalDocket(c *ent.HcmCommand) (*ent.HcmCommand, error) {
	if t.body.ExitLink != nil {
		return c, t.finishExitLink(c)
	}
	if err := t.expireDateVisit(c); err != nil {
		return nil, err
	}
	return c, t.finishDocket(c)
}

// approvalCommandRow 改期子单沿用入口先登记的原单受理号，普通审批仍新记命令。
func (t *approvalTicket) approvalCommandRow(req flow.Request) (*ent.HcmCommand, error) {
	if t.sourceKind() == "ENTRY_DATE" && req.ActionCode == "PER_RESCHEDULE" {
		old, err := t.priorRow(req)
		if err != nil && !ent.IsNotFound(err) {
			return nil, err
		}
		if old != nil {
			return old, nil
		}
	}
	return t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
}

// previewReceipt 只投影批准范围内的字段。
func (t *approvalTicket) previewReceipt() *api.PersonnelApprovalReceipt {
	out := t.receipt()
	out.Proof = t.proof
	if t.receiving == nil {
		out.Data = &api.PersonnelDraftData{StaffNo: t.previewNumber(), ArrivalDate: t.body.Data.ArrivalDate}
	}
	return out
}
