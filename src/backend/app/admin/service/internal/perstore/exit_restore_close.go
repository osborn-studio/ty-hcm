// 原确认继续有效，异常终止只关闭被查明未办成的本次更正。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exitCorrectionClosure 将退还范围限定为本次更正修订新增且尚未转实的预留。
type exitCorrectionClosure struct {
	execution       flow.Execution // 同一受阻更正指令的终止结果。
	releaseRevision int64          // 只供同事务据此查新增预留。
}

// terminate 处置人不能仅凭失权状态或缺少成功回执推定可以关闭。
func (q exitCorrection) terminate(v exitRestoreView, p flow.ExitAmendmentReview) (exitCorrectionClosure, error) {
	if q.decide(v).action != "VERIFY_TERMINATION" || !q.hasApproval() || !q.canClose(v, p) {
		return exitCorrectionClosure{}, roles.ErrConflict
	}
	// 原尝试未查清、代次变化或批准失效事由未经核实，均不退额。
	done, err := p.Terminate(v.execution)
	if err != nil {
		return exitCorrectionClosure{}, err
	}
	return exitCorrectionClosure{execution: done, releaseRevision: q.change.revisionID}, nil
}

// canClose 只有同一更正、同一签署和实际核实的原因相符才能继续核查。
func (q exitCorrection) canClose(v exitRestoreView, p flow.ExitAmendmentReview) bool {
	k := p.Current
	if k.RevisionID != q.change.revisionID || k.ExecutionID != q.change.executionID || p.EmployeeKey != q.original.source.employee {
		return false
	}
	if p.Approval.Submitter != q.submitter.actor || p.Approval.Frozen != q.rule || !q.independentCloser(v, p) {
		return false
	}
	// 不能以原身份暂失权冒充批准依据永久无效。
	switch p.Obstacle {
	case "PER_IDENTITY_LOST":
		return v.submitter.lost(q.submitter) || v.approver.lost(q.approver)
	case "PER_BASIS_INVALID":
		return v.changed || !q.canUse(v.basis)
	}
	return false
}

// lost 只认可原绑定对应的永久失权。
func (r exitRestoreRight) lost(expected exitParty) bool {
	return r.state == "PERMANENT_LOSS" && r.party.actor == expected.actor && r.party.principal == expected.principal
}

// independentCloser 处置者和代理人不能通过别名避开历次经办、已失权者和本人。
func (q exitCorrection) independentCloser(v exitRestoreView, p flow.ExitAmendmentReview) bool {
	r := exitReplacementReview{duty: exitDuty{current: q.original.source, aliases: v.aliases}, handlers: v.handlers, historyVerified: v.historyVerified}
	check := r.partyCheck(exitParty{actor: p.Current.Actor, principal: p.Current.PrincipalKey})
	return r.outsideOriginal(check) && separateExitParty(check, q.submitter) && separateExitParty(check, q.approver) &&
		!check.includesParty(p.Excluded...)
}
