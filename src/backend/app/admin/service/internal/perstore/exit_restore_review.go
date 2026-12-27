// 按实际办理阶段处理授权、在途、跨日和他司现卡，任何一项不满足都不先写主岗。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// review 现权、当前有效依据与恢复条件必须在同一次核查中成立。
func (q exitCorrection) review(v exitRestoreView) string {
	if !keys(v.basis.scope, v.basis.materials) || v.basis.card != "" && !keys(v.basis.card) {
		return "REJECT"
	}
	if result := q.parties(v); result != "" {
		return result
	}
	// 他司入职已送审时先等待，不把暂时的在职范围差异当成原批准永久失效。
	if v.blocksEntry() {
		return v.unavailable()
	}
	// 不能将新资料或新身份代入旧批准。
	if result := q.recheck(v); result != "" {
		return result
	}
	if v.conflict != "" || v.dates.CheckChange(q.original.source.arrangement.LastDay, q.last) != nil {
		return v.unavailable()
	}
	// 未正式解除受阻，禁止凭重新具备资格直接执行。
	return v.ready()
}

// unavailable 已批保留原确认和本次在办。提交与批准前阻止冲突进入下一步。
func (v exitRestoreView) unavailable() string {
	if v.stage == "SUBMIT" || v.stage == "APPROVE" {
		return "REJECT"
	}
	return "WAIT"
}

// blocksEntry 只有改变现值依据的恢复才与他司已送审入职互斥。未知阶段不能当成已办完。
func (v exitRestoreView) blocksEntry() bool {
	if !v.impactsEntry || !v.basis.includesRecovery {
		return false
	}
	switch v.otherEntry {
	case "DRAFT", "RETURNED", "WITHDRAWN", "APPLIED":
		return false
	}
	return true
}

// parties 原更正人和独立审批人分别核权，延后回待离职另验两人的离职资格。
func (q exitCorrection) parties(v exitRestoreView) string {
	if !singleRoots(v.aliases) || !q.validSubmitter(v) {
		return "REJECT"
	}
	// 批准已覆盖恢复时，即便跨日后只补历史，也不得绕过原核准范围。
	dual := !q.revoke && (q.basis.includesRecovery || v.basis.includesRecovery)
	submit := v.submitter.check(q.submitter, dual, v)
	if v.stage == "SUBMIT" {
		return submit
	}
	if !q.independent(v) {
		return "REJECT"
	}
	approve := v.approver.check(q.approver, dual, v)
	// 任一方永久失权都必须独立证明，不得直接终止本次更正。
	if submit == "VERIFY_TERMINATION" || approve == "VERIFY_TERMINATION" {
		return "VERIFY_TERMINATION"
	}
	if submit != "" {
		return submit
	}
	return approve
}

// validSubmitter 申请人和代理身份都须能与员工本人区分。
func (q exitCorrection) validSubmitter(v exitRestoreView) bool {
	a := q.submitter
	check := takeoverInput{candidate: a.actor, principal: a.principal, aliases: v.aliases}
	if a.actor.MemberID == 0 || a.actor.BindingID < 1 || !keys(a.actor.PersonKey) || check.includesParty(q.original.source.employee) {
		return false
	}
	return a.principal == "" || keys(a.principal) && check.root(a.principal) != check.root(a.actor.PersonKey)
}

// independent 复用替代申请的自然人根、历次经办和委托回避判定，不沿用原离职审批。
func (q exitCorrection) independent(v exitRestoreView) bool {
	r := exitReplacementReview{duty: exitDuty{current: q.original.source, aliases: v.aliases},
		handlers: v.handlers, historyVerified: v.historyVerified}
	a := r.partyCheck(q.approver)
	return r.outsideOriginal(a) && separateExitParty(a, q.submitter)
}

// check 临时失权、换人或换绑只能等原身份；永久失权也须另经独立核实。
func (r exitRestoreRight) check(expected exitParty, dual bool, v exitRestoreView) string {
	if r.party.actor != expected.actor || r.party.principal != expected.principal {
		return v.unavailable()
	}
	if r.state == "PERMANENT_LOSS" && v.execution.State != "" {
		return "VERIFY_TERMINATION"
	}
	if r.state != "ACTIVE" || !r.party.authorized || dual && !r.exit {
		return v.unavailable()
	}
	return ""
}

// recheck 送审和批准前核查变化须补记，批准后不能就地替换依据。
func (q exitCorrection) recheck(v exitRestoreView) string {
	if v.stage == "SUBMIT" || v.stage == "APPROVE" {
		// 内容变化必须重新准备，只有核查依据变化才可原单补核。
		if v.changed && v.stage == "APPROVE" {
			return "RETURN"
		}
		if v.changed {
			return "REJECT"
		}
		if v.basis != q.basis {
			return "RECHECK"
		}
		return ""
	}
	// 批准依据已经无法沿用时交独立处置，不能在这里直接终止。
	if !q.hasApproval() {
		return "REJECT"
	}
	if v.changed || !q.canUse(v.basis) {
		return "VERIFY_TERMINATION"
	}
	return ""
}

// ready 已批后复用实际发起前的指令校验，封止在途和已收到结果均不能重新执行。
func (v exitRestoreView) ready() string {
	if v.stage == "SUBMIT" || v.stage == "APPROVE" {
		return ""
	}
	e := v.execution
	if e.State == "BLOCKED" {
		return "WAIT"
	}
	// 只判定能否进入办理，不发送也不在此处推进版本。
	c := flow.Command{Action: "DISPATCH", At: v.at, ExpectedVersion: e.Version, Authorized: v.submitter.party.authorized,
		InitiatorKey: v.submitter.party.actor.PersonKey, Eligible: v.approver.party.authorized}
	next, err := flow.Execute(e, c)
	if err != nil || next.State != "CHECKING" || e.ReceiptKey != "" || e.ResultRef != "" {
		return "REJECT"
	}
	return ""
}

// hasApproval 已批执行必须关联本次真实更正的冻结依据。
func (q exitCorrection) hasApproval() bool {
	b := q.rule
	_, err := per.BusinessPeriod(q.basis.day, q.basis.day)
	return err == nil && keys(q.approvalRef, q.basis.scope, q.basis.materials) && b.RuleID > 0 && b.Steps == 1 &&
		b.Digest == q.change.effect.InputDigest && !b.EffectiveAt.IsZero() && q.change.separate(q.original.issue)
}

// canUse 已覆盖恢复时仍复核现卡和原范围，即使实际日已经过了新末日。
func (q exitCorrection) canUse(b exitRestoreBasis) bool {
	old := q.basis
	// 批准时已须核恢复但没有覆盖，不能拖到新截止后再借历史补回。
	required := q.revoke || q.last >= old.day || b.includesRecovery
	if b.day < old.day || required && !old.includesRecovery || b.scope != old.scope {
		return false
	}
	return !old.includesRecovery || b.card == old.card && b.materials == old.materials
}
