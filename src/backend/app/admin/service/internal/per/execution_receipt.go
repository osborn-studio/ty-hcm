// 人事入职回执适配公共执行状态机，只返回调用方需要持久化的状态和副作用信号。
package per

import "go-wind-admin/app/admin/service/internal/flow"

// personnelHandler 两种人事执行共用核对规则，指令身份仍须逐项相等。
func personnelHandler(code string) bool { return code == "PER_ENTRY" || code == "PER_TERM" }

// EntryResult 描述一次回执核对后的执行状态及预占处置信号。
type EntryResult struct {
	Next    flow.Execution // 核对后的执行状态，失败时保留原状态。
	Changed bool           // 执行记录是否发生新变更。
	Release bool           // 本次新终止后是否允许释放未转实预占。
}

// ReconcileEntry 复用公共回执规则核对入职指令，失败时不产生任何变更或释放。
func ReconcileEntry(e flow.Execution, r flow.Receipt) (EntryResult, error) {
	// 其他处理方必须由各自适配器核对。
	if !personnelHandler(e.Identity.HandlerCode) {
		return EntryResult{Next: e}, flow.ErrInvalid
	}
	// 所有尝试、状态和证据判定均由公共状态机完成。
	next, err := flow.ApplyReceipt(e, r)
	if err != nil {
		return EntryResult{Next: e}, err
	}
	// 仅本次新转为终止的记录可以释放预占。
	return EntryResult{Next: next, Changed: next != e,
		Release: e.Identity.HandlerCode == "PER_ENTRY" && e.State != "TERMINATED" && next.State == "TERMINATED"}, nil
}

// EntryQuery 返回待核指令的原关联依据和尝试号，不提供任何重发动作。
func EntryQuery(e flow.Execution) (flow.Effect, int32, error) {
	// 仅具备正尝试的入职指令可以按原号回查。
	if !personnelHandler(e.Identity.HandlerCode) || e.AttemptNo <= 0 {
		return flow.Effect{}, 0, flow.ErrInvalid
	}
	// 正常待核和登记终止意图后的封止核对均沿用原指令。
	if e.State == "CHECKING" || (e.State == "BLOCKED" && e.TerminateCommandID != 0) {
		return e.Identity, e.AttemptNo, nil
	}
	return flow.Effect{}, 0, flow.ErrState
}
