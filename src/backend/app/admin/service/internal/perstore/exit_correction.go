// 已确认离职的更正桥接。所有输入均由调用方持有原单锁后批量查得。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// ExitIssue 独立受理、执行指令及批准内容，不能借用另一修订。
type ExitIssue struct {
	Revision *ent.HcmRevision  // 冻结的审批原件。
	Row      *ent.HcmExecution // 对应执行号。
	Value    flow.Execution    // 已核对指令的当前状态。
}

// issue 每份受理必须有自己的批准号及对应执行。
func (i ExitIssue) issue() exitIssue {
	r, e := i.Revision, i.Row
	if r == nil || r.AcceptNo == nil || e == nil || r.ID != e.RevisionID || r.ApprovalState != "APPROVED" {
		return exitIssue{}
	}
	return exitIssue{caseID: r.CaseID, revisionID: r.ID, executionID: e.ID, acceptance: *r.AcceptNo, effect: i.Value.Identity}
}

// ExitCheck 经办签署的恢复范围，独立于终审和实际执行的现况。
type ExitCheck struct {
	Day       string // 属地核查日。
	Scope     string // 工作及门店摘要。
	Materials string // 当前资料版本。
	Card      string // 当前卡引用。
	Recovery  bool   // 是否涉及恢复现值。
}

// ExitCorrection 保存真实核查日及双人资格，供提交、批准和执行三次判定使用。
type ExitCorrection struct {
	Checked    ExitCheck           // 当前经办最近一次独立签署。
	ExitOrigin                     // 最新生效离职。
	Last       string              // 新末日。
	Revoke     bool                // 撤销离职。
	Dates      per.ExitDateBasis   // 原雇佣的自然期间及锁定段。
	Day        string              // 实际核查日。
	Scope      string              // 公司和门店范围依据。
	Materials  string              // 现行资料版本摘要。
	Card       string              // 沿用的现卡引用。
	Primary    orgfacts.Assignment // 结束时的实际主岗。
	Capacity   orgfacts.Period     // 经编制侧复核的补回范围。
	Exempt     bool                // 已证实免占。
	Applicant  flow.Actor          // 更正经办人。
	Checker    flow.Actor          // 独立审批人。
	Principal  string              // 受托审批的原委托人。
	Dual       bool                // 另核离职申请及批准资格。
	Handlers   []string            // 同根原单历任经办。
	Rule       flow.Basis          // 本次实际采用的规则。
	Change     ExitIssue           // 更正本身的批准。
	Pending    ExitIssue           // 仅未来待确认安排使用。
}

// Correction 每一阶段都复用原件一致、资格、重入、容量及安排方向的统一判定。
func (v *LockedExit) Correction(c ExitCorrection, stage string) (string, error) {
	if v.execution.ReceiptKey == nil || v.revision.AcceptNo == nil {
		return "", flow.ErrConflict
	}
	old := ExitIssue{Revision: v.revision, Row: v.execution, Value: c.Execution}
	confirmed := exitConfirmed{source: v.origin(c.ExitOrigin), issue: old.issue(), receipt: *v.execution.ReceiptKey}
	q, f := c.review(confirmed, stage)
	result := v.correction(q, f)
	if stage == "EXECUTE" && result.action == "APPLY" && result.write != nil {
		return result.write.mode, nil
	}
	if result.action != stage || stage == "EXECUTE" {
		return "", flow.ErrConflict
	}
	return stage, nil
}

// review 执行与审批同事务，复核时仍使用本次实际签署人和已核资料版。
func (c ExitCorrection) review(old exitConfirmed, stage string) (exitCorrection, exitRestoreView) {
	b := exitRestoreBasis{day: c.Day, scope: c.Scope, materials: c.Materials, card: c.Card, includesRecovery: c.Revoke || c.Last >= c.Day}
	q := exitCorrection{original: old, last: c.Last, revoke: c.Revoke, basis: b, rule: c.Rule, change: c.Change.issue(),
		submitter: exitParty{actor: c.Applicant, authorized: true}, approver: exitParty{actor: c.Checker, authorized: true, principal: c.Principal}}
	if stage != "SUBMIT" {
		prior := c.Checked
		q.basis = exitRestoreBasis{day: prior.Day, scope: prior.Scope, materials: prior.Materials, card: prior.Card, includesRecovery: prior.Recovery}
	}
	q.approvalRef = q.change.acceptance
	f := exitRestoreView{current: old, at: c.At, stage: stage, dates: c.Dates, basis: b, aliases: c.Aliases, historyVerified: true, handlers: c.Handlers,
		submitter: exitRestoreRight{party: q.submitter, state: "ACTIVE", exit: c.Dual}, approver: exitRestoreRight{party: q.approver, state: "ACTIVE", exit: c.Dual},
		execution: c.Change.Value, primary: c.Primary, occupancy: "OCCUPIED", capacity: c.Capacity, fresh: c.Pending.issue()}
	// 免占与旧占用是两条互斥依据。
	if c.Exempt {
		f.occupancy = "EXEMPT"
	}
	return q, f
}
