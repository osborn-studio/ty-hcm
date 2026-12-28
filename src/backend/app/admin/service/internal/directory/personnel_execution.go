// 人事执行独立核验受理修订和执行版本，不从请求读取资格和处理结果。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// executionAction 复用预览和确认的请求保护。
func executionAction(q *api.PersonnelApprovalAction, write bool) bool {
	switch q.Action {
	case "DISPATCH", "CHECK", "RESTORE", "REOPEN", "BLOCK":
		if q.Reason != "" {
			return false
		}
	case "CANCEL", "TERMINATE", "CONFIRM_CANCEL", "NO_SHOW":
		if !orgText(q.Reason) {
			return false
		}
	default:
		return false
	}
	// 确认必须绑定本次预览。
	if write {
		return validKey(q.RequestId) && len(q.Proof) == 64
	}
	return q.RequestId == "" && q.Proof == ""
}

// executionEntry 每次命令都从当前账套加载原批准及执行依据。
func (w Workflow) executionEntry(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	var out *api.PersonnelApprovalReceipt
	var delivery *entryDelivery
	var rejected bool
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		t, err := x.executionTicket(id)
		if err != nil {
			return err
		}
		// 从本次登录的服务上下文获取处理方。
		t.processor, _ = ctx.Value(entryProcessorKey{}).(EntryProcessor)
		out, err = w.allowedEntry(t, q, write)
		delivery, rejected = t.delivery, t.rejected
		return err
	})
	// 失效决定独立留证并已提交，此时才向原签署返回冲突。
	if err == nil && rejected {
		return nil, ErrConflict
	}
	// 仅新登记且已经提交的投递才可调用处理方。
	if err == nil && delivery != nil {
		return w.deliverEntry(ctx, delivery, out), nil
	}
	return out, err
}

// executionTicket 核对原单、批准、不可变指令及处置所需资格。
func (x *workSession) executionTicket(id int64) (*entryExecution, error) {
	rows, err := x.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, roles.ErrNotFound
	}
	t := rows[0]
	// 原人或独立办理人不得跨门店使用原号。
	if t.me == nil || t.entryStore(t.body.Object) != t.body.Store {
		return nil, ErrForbidden
	}
	if t.Value.State != "APPROVED" || t.execution == nil || t.selectRule() != nil {
		return nil, ErrConflict
	}
	// 原绑定永久终止必须有核准记录。
	return t.readExecution()
}

// readExecution 对照不可变原单与执行身份。
func (t *approvalTicket) readExecution() (*entryExecution, error) {
	if err := t.markEnded([]*ticket{t.ticket}); err != nil {
		return nil, err
	}
	e, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil || !t.validInstruction(e) {
		return nil, ErrConflict
	}
	return &entryExecution{approvalTicket: t, current: e}, nil
}

// validInstruction 拒绝借用另一修订、执行方或原始身份。
func (t *approvalTicket) validInstruction(e flow.Execution) bool {
	k, v, r := e.Identity, t.Value, t.execution
	return k.BookID == t.Actor.BookID && k.TenantID == t.Actor.TenantID && k.HandlerCode == t.handlerCode() && k.InstructionKey == t.revisionRef() &&
		k.EffectKey == t.revisionRef() && k.InputDigest == v.Frozen.Digest && e.DueAt.Equal(v.Frozen.EffectiveAt) && r.RevisionID == t.row.ID &&
		r.InitiatorBindingID == v.Owner.BindingID && r.OwnerMemberID == int64(v.Owner.MemberID) && r.ExecutorKey == k.HandlerCode
}

// entryExecution 当前请求锁内有效。
type entryExecution struct {
	*approvalTicket
	auto       *dateContinuation         // 已批亲验改期的自动续办来源
	amendedDue time.Time                 // 已核准改期的执行起点
	current    flow.Execution            // 本事务读取的指令
	processor  EntryProcessor            // 应用装配的受控服务
	term       *termChange               // 已重新核准的雇佣异动
	local      *localEntry               // 当前事务的本地生效资料
	delivery   *entryDelivery            // 本次提交后唯一允许投递的尝试
	gate       per.EntryGate             // 实时授权
	facts      EntryFacts                // 到岗、服务资格或永久失效凭据
	registered *perstore.ExecutionRecord // 已登记原单的有效指令和签署。
	closing    perstore.Closure          // 经核实的期间、未生效证明和原始签署人。
	stop       *EntryStopFacts           // 本次独立终止的实到、跟进和在途余额
	exhaustion *ent.HcmPerSeries         // 当前确需新号且已双核用尽的号段
	bindingEnd string                    // 原提交绑定正式终结的版本依据，仅在已批准入职的受阻签署中使用。
	rejected   bool                      // 保留失效决定后才返回拒绝。
}

// entryOperator 当前经办资格与原身份必须同时满足。
func (t *entryExecution) entryOperator(action string) bool {
	// 新旧离职原单都不能从通用终止入口关闭。
	if action == "TERMINATE" && t.row.FormKey == "exit" {
		return false
	}
	if t.owners != nil {
		return t.registeredOperator(action)
	}
	// 未登记的原单保留发起人办理和独立授权两条路径。
	actor := workActor(t.me)
	edit := t.permit(t.me, "entry", "submit", "DRAFT")
	owner := actor == t.Value.Owner && edit
	switch action {
	case "REOPEN":
		return edit
	case "CANCEL":
		return owner
	case "DISPATCH", "CHECK":
		if owner {
			return true
		}
	}
	return t.independentExecution(actor, action)
}

// independentExecution 终止要求独立核准，执行授权不得替代。
func (t *entryExecution) independentExecution(actor flow.Actor, action string) bool {
	op := "execute"
	if action == "TERMINATE" {
		op = "terminate"
	}
	return t.independentHandler(actor) && t.permit(t.me, op, "execute", t.current.State)
}

// entryCommand 重放同一命令不再调用处理方。
func (t *entryExecution) entryCommand(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	req, err := t.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	if !t.entryOperator(q.Action) {
		return t.deniedEntry(q, req, write)
	}
	if write {
		// 该原命令必须确由当前身份提交。
		old, err := t.prior(req)
		if err != nil {
			return nil, err
		}
		if old != nil {
			if err := t.checkClosureReplay(old); err != nil {
				return nil, err
			}
			return t.receipt(), nil
		}
	}
	return t.changeEntry(q, req, write)
}

// deniedEntry 目标段系统错误优先于无权或终态回读，其他执行拒绝口径不变。
func (t *entryExecution) deniedEntry(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if t.endErr != nil {
		return nil, t.endErr
	}
	return t.terminalReplay(q, req, write)
}

// changeEntry 任一版本变更，必须重新核实。
func (t *entryExecution) changeEntry(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if !t.validVersion(q) {
		// 仅已登记关闭的确认写可独立留失效结果，预览和其他写仍直接拒绝。
		staleClose := write && t.owners != nil && (q.Action == "TERMINATE" || q.Action == "CONFIRM_CANCEL")
		if !staleClose {
			return nil, ErrConflict
		}
		return t.staleClosure(q, req)
	}
	// 受阻等处置依赖原单登记及指令证据，旧执行不能绕过登记。
	if t.owners != nil {
		return t.changeRegistered(q, req, write)
	}
	if q.Action == "BLOCK" || q.Action == "CONFIRM_CANCEL" || q.Action == "NO_SHOW" {
		return nil, ErrInvalid
	}
	if q.Action == "REOPEN" {
		return t.reopen(q, req, write)
	}
	return t.planEntry(q, req, write)
}

// validVersion 执行不修改原批准结果。
func (t *entryExecution) validVersion(q *api.PersonnelApprovalAction) bool {
	v := t.Value
	return q.RevisionNo == fmt.Sprint(v.Number) && q.ExpectedVersion == fmt.Sprint(v.Version) && q.Generation == v.Generation && q.ExecutionVersion == fmt.Sprint(t.current.Version)
}

// terminalReplay 原终止人仍有处置资格且请求与已登记命令一致时只回读状态。
func (t *entryExecution) terminalReplay(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if !write || q.Action != "TERMINATE" || t.current.TerminateCommandID <= 0 {
		return nil, ErrForbidden
	}
	if !t.independentHandler(workActor(t.me)) || !t.permit(t.me, "terminate", "execute", "BLOCKED") {
		return nil, ErrForbidden
	}
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	// 只回读终止意图登记时的命令。
	if old == nil || old.ID != t.current.TerminateCommandID {
		return nil, ErrForbidden
	}
	return t.receipt(), nil
}
