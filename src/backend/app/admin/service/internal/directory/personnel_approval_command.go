// 原单受理使用同一企业锁。预览与确认分别从服务器取得全部依赖。
package directory

import (
	"context"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Approval 分离只读预览和实际确认，禁止草稿或组织操作进入。
func (w Workflow) Approval(ctx context.Context, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(q.GetCaseId())
	if err != nil || fmt.Sprint(id) != q.CaseId || !validExitFields(q.Action, q.ExitChange) {
		return nil, ErrInvalid
	}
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
	return w.approvalChange(ctx, id, q, write)
}

// approvalChange 审批操作不得借用执行版本。
func (w Workflow) approvalChange(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		rows, err := x.approvalTickets(id)
		if err != nil {
			return err
		}
		// 未获权不回显单据内容。
		if len(rows) != 1 {
			return roles.ErrNotFound
		}
		if w.restrictLegacy(rows[0], q.Action) {
			return rows[0].legacyActor(q.Action)
		}
		if q.Action == "RECHECK_EXIT" {
			out, err = rows[0].recheckExitLink(q, write)
		} else {
			out, err = rows[0].respond(q, write)
		}
		return err
	})
	return out, err
}

// validApproval 预览不受理也不允许预先指定凭据。
func validApproval(q *api.PersonnelApprovalAction, write bool) bool {
	if !slices.Contains([]string{"SUBMIT", "APPROVE", "RETURN", "WITHDRAW", "REVISE", "SUSPEND", "REASSIGN", "EXCEPTION_RETURN", "RECHECK_EXIT"}, q.Action) {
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
func (t *approvalTicket) respond(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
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
	return t.respondCommand(q, write)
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
func (t *approvalTicket) respondCommand(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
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
		return t.acceptApproval(q, req)
	}
	return t.newApproval(q, req, false)
}

// acceptApproval 先判定重复受理，避免把重发误判为迟到写入。
func (t *approvalTicket) acceptApproval(q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old == nil {
		return t.newApproval(q, req, true)
	}
	// 非候选池任务可有同人同代的两次决定，须带原命令定位。
	if t.pool == nil && (q.Action == "APPROVE" || q.Action == "RETURN") {
		return t.pastReceipt(q, old)
	}
	return t.replayed(q)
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
	if err := t.prepareDocket(q.Action); err != nil {
		return nil, err
	}
	return t.perform(q, req, write)
}

// approvalCommand 冻结申请者账号、企业身份和绑定版本。
func (t *approvalTicket) approvalCommand(q *api.PersonnelApprovalAction) (flow.Request, error) {
	req := t.request(q.Action, q.RequestId, caseRef(t.record.ID), q)
	req.ActionCode = "PER_" + q.Action
	actor, err := t.approvalActor(q)
	req.ActorKey = actor
	return req, err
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

// perform 比对冻结摘要后才允许条件更新、预占及派单。
func (t *approvalTicket) perform(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	move, err := t.docketMove(q)
	if err != nil {
		return nil, err
	}
	// 同单核实目标公司的旧号归属和实时余量，不向预览人派具体号码。
	if err = t.numberFinding(); err != nil {
		return nil, err
	}
	t.bindApprovalProof()
	if !write {
		return t.previewReceipt(), nil
	}
	// 旧权限、路由、版本和原件都使旧预览失效。
	if t.proof != q.Proof {
		return nil, ErrConflict
	}
	before := t.Value.Version
	if err = t.persistMove(move, q); err != nil {
		return nil, err
	}
	return t.finishApproval(req, before)
}

// bindApprovalProof 核对本单的资料版本和接收人实际可见内容，不改变旧单原有凭据。
func (t *approvalTicket) bindApprovalProof() {
	if v := t.exitReview; v != nil {
		t.proof = orgDigest(t.proof, v.cut, v.current, v.dates, v.link, v.recovery, v.cutReceipt, v.restore, v.checkedID)
	}
	if t.docketBasis != nil {
		t.proof = orgDigest(t.proof, t.docketBasis)
	}
	if t.receiving != nil {
		t.proof = orgDigest(t.proof, t.receiving)
	}
}

// finishApproval 原事件和新办理进度同事务落账。
func (t *approvalTicket) finishApproval(req flow.Request, before int64) (*api.PersonnelApprovalReceipt, error) {
	if err := t.logApproval(req, before); err != nil {
		return nil, err
	}
	// 终审先由 readyEntry 建立唯一执行，再关联人事有效代。
	if t.body.ExitLink != nil {
		return t.receipt(), nil
	}
	if err := t.instructApproved(); err != nil {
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
func (t *approvalTicket) logApproval(req flow.Request, before int64) error {
	c, err := t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
	if err != nil {
		return err
	}
	if err = t.docketParticipation(c); err != nil {
		return err
	}
	// 记录本次动作而非原单批准。
	_, err = t.log(c, caseRef(t.record.ID), workLog{Revision: t.Value.Number, Before: before, After: t.Value.Version, Receipt: t.Value.State, ReasonDigest: orgDigest(t.Value.Reason)})
	if err != nil {
		return err
	}
	if t.body.ExitLink != nil {
		return t.finishExitLink(c)
	}
	return t.finishDocket(c)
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
