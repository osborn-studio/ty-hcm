// 以锁内查得的在用安排和各方现权调用替代判定，拒绝离开原工作的复核。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"time"
)

// ExitSubstitution 仅在独立核实人、申请人和审批人的动作权限分别核准后构造。
type ExitSubstitution struct {
	Original  flow.Actor              // 在用离职提交人。
	Reviewer  flow.Actor              // 实际核实人。
	Applicant flow.Actor              // 本单经办。
	Signer    flow.Actor              // 审批人，申请时为空。
	Principal string                  // 审批委托方。
	Proof     flow.ExitExecutionProof // 封止及未采用依据。
	Loss      string                  // 终结依据。
	Zone      string                  // 工作属地时区。
	At        time.Time               // 实际核查时刻。
	Handlers  []string                // 历次经办和提出人。
	Reviewers []string                // 其余核实人和委托方。
	Aliases   map[string]string       // 已核准的人员别名。
}

// AcceptReplacement 原单关联关系和角色均须与本次锁内事实一致，申请内容由服务器另外逐项核对。
func (v *LockedExit) AcceptReplacement(q ExitSubstitution) bool {
	c, p := v.cut, q.Proof
	s := per.ExitSchedule{Tenant: p.Original.Identity.TenantID, Employment: v.job.EmploymentNo, LastDay: c.LastDay.Format(time.DateOnly), State: c.State, Zone: q.Zone}
	a := per.ExitArrangement{ExitSchedule: s, RevisionID: c.RevisionID, CutoffEpoch: c.CutoffEpoch, SubmitBindingID: c.SubmitBindingID}
	src := exitSource{arrangement: a, company: v.job.EmployerKey, employee: v.person, submitter: q.Original, effect: p.Original.Identity, basisDigest: p.BasisDigest}
	actual, err := v.source(src)
	if err != nil || actual != p.Original || v.execution.ID != p.ExecutionID || q.Loss == "" {
		return false
	}
	// 同一雇佣的其他事项已由 LoadExitInterlock 排除。
	return q.accept(src)
}

// accept 申请只接受直接经办，审批须把实签人与委托人同时纳入回避。
func (q ExitSubstitution) accept(src exitSource) bool {
	p := q.Proof
	original := exitDuty{current: src, checkedBinding: q.Original.BindingID, entitlement: "PERMANENT_LOSS", at: q.At, aliases: q.Aliases}
	proposed := exitReplacement{source: src, reviewer: exitParty{actor: q.Reviewer, authorized: true}, applicant: exitParty{actor: q.Applicant, authorized: true},
		lossRef: q.Loss, executionID: p.ExecutionID, generation: p.Generation, blockID: p.BlockID}
	r := exitReplacementReview{duty: original, proposal: proposed, proof: p, required: true, historyVerified: true, handlers: q.Handlers, otherReviewers: q.Reviewers}
	if q.Signer == (flow.Actor{}) {
		return r.canSubmit()
	}
	r.duty.busy.Replacement = true
	return r.canApprove(proposed, exitParty{actor: q.Signer, principal: q.Principal, authorized: true})
}

// RequiresExit 只有批准指向的同一工作仍未离职时，才可核实未办或申请替代。
func (v *LockedExit) RequiresExit(number string) bool {
	return v != nil && v.job != nil && v.job.EmploymentNo == number && v.job.ExitRef == nil && v.cut != nil && v.cut.State == "PENDING"
}
