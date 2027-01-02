// 已提交的投递意图和回执落库分属两个事务。中断时按原号查实。
package directory

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// entryDelivery 仅来自已提交的本次新尝试，重放不能创建。
type entryDelivery struct {
	auto      *dateContinuation // 本次批准明确绑定的原查验者
	caseID    int64             // 原单
	command   *ent.HcmCommand   // 处置命令
	state     flow.Execution    // 已登记尝试
	processor EntryProcessor    // 原服务
}

// deliverEntry 不在提交前发出。回执事务不明时，仍以已登记的待核状态响应。
func (w Workflow) deliverEntry(ctx context.Context, d *entryDelivery, accepted *api.PersonnelApprovalReceipt) *api.PersonnelApprovalReceipt {
	var out *api.PersonnelApprovalReceipt
	// 用同一原单预查账号，但不重试含外部投递的回调。
	err := w.runPERAction(ctx, d.caseID, false, func(x *workSession) error {
		var err error
		out, err = x.sendEntry(d)
		return err
	})
	// 页面只能显示待核，中断原因必须留在后端日志。
	if err != nil {
		logDelivery(ctx, d.caseID, err)
		return accepted
	}
	return out
}

// logDelivery 只记类别、原单编号和追踪号，不写错误原文。采集故障不改变已受理的结果。
func logDelivery(ctx context.Context, id int64, err error) {
	// 受控入口都已有追踪号，单独调用时另建一个。
	if perlog.Trace(ctx) == "" {
		var fault error
		if ctx, fault = perlog.Begin(ctx, "APPROVAL"); fault != nil {
			return
		}
	}
	_ = perlog.RecordCase(ctx, deliveryOutcome(err), id, err)
}

// deliveryOutcome 复核没通过归为拒绝，要找人处理。超时和其他故障沿用后台任务的分类。
func deliveryOutcome(err error) string {
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrForbidden) {
		return "REFUSED"
	}
	return jobOutcome(err)
}

// sendEntry 重新核验提交的唯一尝试及其依赖，防止二次派发。
func (x *workSession) sendEntry(d *entryDelivery) (*api.PersonnelApprovalReceipt, error) {
	t, err := x.executionTicket(d.caseID)
	if err != nil {
		return nil, err
	}
	return t.sendAttempt(d)
}

// sendAttempt 页面首次投递和后台接着办走同一条核对，只认已经登记的那次尝试。
func (t *entryExecution) sendAttempt(d *entryDelivery) (*api.PersonnelApprovalReceipt, error) {
	t.auto = d.auto
	if t.current != d.state || d.auto == nil && !t.entryOperator("DISPATCH") {
		return nil, ErrConflict
	}
	t.processor = d.processor
	// 在已提交的尝试上再次核对实际确认和当前指令，只允许本次联系处理方。
	if t.owners != nil {
		return t.sendRegistered(d)
	}
	if err := t.inspectEntry("DISPATCH"); err != nil {
		return nil, err
	}
	// 批准后至投递之间任一资格变更均阻止首次发送。
	if t.entryIssue() != "" {
		return nil, ErrConflict
	}
	return t.receiveEntry(d.command, "DISPATCH")
}

// sendRegistered 已登记单据必须先在投递事务重核资格、期间及当前代。
func (t *entryExecution) sendRegistered(d *entryDelivery) (*api.PersonnelApprovalReceipt, error) {
	if err := t.loadRegistered("DISPATCH"); err != nil {
		return nil, err
	}
	// 任一实际阻碍都不能产生投递回执。
	if t.entryIssue() != "" || t.closing.Cause != "" {
		return nil, ErrConflict
	}
	return t.registeredReceipt(d.command, "DISPATCH")
}

// receiveEntry 处理错误使本次事务回滚，不能把断连推断为未生效。
func (t *entryExecution) receiveEntry(cmd *ent.HcmCommand, mode string) (*api.PersonnelApprovalReceipt, error) {
	r, err := t.handleEntry(mode)
	if err != nil {
		return nil, err
	}
	result, err := per.ReconcileEntry(t.current, r)
	if err != nil {
		return nil, err
	}
	if err = t.saveEntry(cmd, result.Next); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}
