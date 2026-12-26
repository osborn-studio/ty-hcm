// 已确认离职更正只能沿原改动指令核实终止，原离职不进入本入口。
package flow

// ExitAmendmentReview 采用人事执行原有签署、回查和独立处置依据。
type ExitAmendmentReview personnelExecutionReview

// Terminate 仅对已受阻且无法继续使用原批准的离职关联改动复用独立终止判定。
func (q ExitAmendmentReview) Terminate(e Execution) (Execution, error) {
	k := q.Current
	if k.Business != "AMEND" || k.RootBusiness != "EXIT" || q.Request.Action != "TERMINATE" {
		return e, ErrState
	}
	// 实际锁期和暂时依赖不能作为永久失权或批准失效的证明。
	if q.Obstacle != "PER_IDENTITY_LOST" && q.Obstacle != "PER_BASIS_INVALID" {
		return e, ErrState
	}
	return resolvePersonnelExecution(e, personnelExecutionReview(q))
}
