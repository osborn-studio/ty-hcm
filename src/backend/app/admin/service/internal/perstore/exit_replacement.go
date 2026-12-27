// 只判定当前离职的资格。替代不移交原批准，也不在这里封存或生成修订。
package perstore

import (
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// exitParty 表示经本次动作授权核实的实际人及其委托方。
type exitParty struct {
	actor      flow.Actor // 执行动作的原始人员、成员和实际绑定。
	principal  string     // 委托者的原始人员键，直接办理时留空。
	authorized bool       // 对应动作、代理、公司和门店均已核权。
}

// exitSource 对照同一工作、当前截止和原单冻结内容，恢复或替代后仅接受新修订。
type exitSource struct {
	arrangement per.ExitArrangement // 唯一有效的待确认安排。
	company     string              // 原雇佣所在公司。
	employee    string              // 员工本人自然人键。
	submitter   flow.Actor          // 当前安排提交人，未确认前的改期不换人。
	principal   string              // 当前提交人的委托来源。
	effect      flow.Effect         // 原执行依据，含企业、账套及冻结离职内容摘要。
	basisDigest string              // 计入最新截止及指令代次的有效摘要。
}

// exitDuty 只读取当前有效安排的复核结果，已办结修订和原审批人不承担新提交责任。
type exitDuty struct {
	current        exitSource        // 锁内重读的现行安排。
	checkedBinding int64             // 本次实际核查的原提交绑定，换绑后的账号不能替代。
	entitlement    string            // 原绑定的现权、暂失、可恢复换绑或已核实永久失权。
	at             time.Time         // 业务核查时刻。
	busy           per.ExitInterlock // 同一雇佣与原单上的实际在途办理。
	aliases        map[string]string // 已批准的人员别名到当前自然人根。
}

// matches 先锁定本次核权所据的唯一安排和提交人原绑定。
func (d exitDuty) matches(expected exitSource) bool {
	s := d.current
	if s != expected || !s.arrangement.Pending() || !singleRoots(d.aliases) {
		return false
	}
	// 员工、公司、当前提交人和有效指令必须同源。
	return s.submitter.MemberID > 0 && s.submitter.BindingID == s.arrangement.SubmitBindingID &&
		d.checkedBinding == s.submitter.BindingID && s.arrangement.Tenant == s.effect.TenantID &&
		keys(s.company, s.employee, s.submitter.PersonKey) && (s.principal == "" || keys(s.principal))
}

// canConfirm 只核对确认资格和截止，另由确认事务查执行状态、撤权和编制。
func (d exitDuty) canConfirm(expected exitSource, signer exitParty) bool {
	if !d.matches(expected) || d.entitlement != "ACTIVE" || d.busy != (per.ExitInterlock{}) {
		return false
	}
	// 确认人可另找，不能由员工本人或其代理确认自己的离职。
	q := takeoverInput{candidate: signer.actor, principal: signer.principal, aliases: d.aliases}
	a := signer.actor
	if !signer.authorized || a.MemberID == 0 || a.BindingID <= 0 || !keys(a.PersonKey) || q.includesParty(expected.employee) {
		return false
	}
	if signer.principal != "" && (!keys(signer.principal) || q.root(signer.principal) == q.root(a.PersonKey)) {
		return false
	}
	status, err := d.current.arrangement.At(d.at)
	return err == nil && status.OffRoster
}

// exitReplacement 冻结本次申请依据，最终同意时须与锁内重查的失权事实相符。
type exitReplacement struct {
	source      exitSource // 不得夹带改期、取消或其他离职内容。
	reviewer    exitParty  // 独立核实未办与永久失权的有权处置人。
	applicant   exitParty  // 另有离职办理权且未参与独立核实的 HR。
	lossRef     string     // 已核准的现行提交人永久失权记录。
	executionID int64      // 关联原执行。
	generation  int64      // 当前指令代次。
	blockID     int64      // 受阻证据号，待生效时为零。
}

// exitReplacementReview 提交和最终同意各自取一次锁内事实，不能使用草稿时查得的资格。
type exitReplacementReview struct {
	duty            exitDuty                // 重查当下唯一安排和原提交人现权。
	proposal        exitReplacement         // 本次重查的申请内容、经办资格和失权依据。
	proof           flow.ExitExecutionProof // 当前安排原执行的核实结果。
	required        bool                    // 仍须按现行安排离职，其他业务冲突已查清。
	historyVerified bool                    // 历次经办、提出、核实及委托身份均已查全。
	handlers        []string                // 原离职和关联申请的历次经办、提出人及其委托来源。
	otherReviewers  []string                // 共同参与本次独立核实的其余人员及其委托来源。
}

// canSubmit 替代本身不受最后工作日限制，原单已有其他在办时不得提出。
func (q exitReplacementReview) canSubmit() bool {
	return q.duty.busy == (per.ExitInterlock{}) && q.eligible()
}

// canApprove 只允许锁内当前在审的这一份替代，原提交人已恢复或条件变化时拒绝。
func (q exitReplacementReview) canApprove(pending exitReplacement, signer exitParty) bool {
	if q.duty.busy != (per.ExitInterlock{Replacement: true}) || pending != q.proposal || !q.eligible() {
		return false
	}
	// 新审批人与原、新经办、员工、历次提出人及其委托人回避。
	check := q.partyCheck(signer)
	return signer.authorized && q.outsideOriginal(check) && separateExitParty(check, pending.applicant)
}

// eligible 临时失权和可恢复换绑只能等待，不能转给新办理人。
func (q exitReplacementReview) eligible() bool {
	p, d := q.proposal, q.duty
	if !d.matches(p.source) || d.entitlement != "PERMANENT_LOSS" || !q.required || !keys(p.lossRef) {
		return false
	}
	// 时区和当前截止仍须有效，不因核实日晚于截止而延期或重算。
	if _, err := d.current.arrangement.At(d.at); err != nil || !q.checkedExecution() {
		return false
	}
	reviewer, applicant := q.partyCheck(p.reviewer), q.partyCheck(p.applicant)
	if !p.reviewer.authorized || !q.outsideOriginal(reviewer) {
		return false
	}
	// 经办 HR 不得以本人或代理身份参与过这次独立核实。
	return p.applicant.authorized && q.separateSubmitter(applicant) && separateExitParty(applicant, p.reviewer) &&
		keys(q.otherReviewers...) && !applicant.includesParty(q.otherReviewers...)
}

// checkedExecution 原单修订、批准内容、指令代和受阻依据须与查证结果完全一致。
func (q exitReplacementReview) checkedExecution() bool {
	p, v := q.proposal, q.proof
	s := p.source
	if s.arrangement.RevisionID != v.RevisionID || s.effect != v.Original.Identity || s.basisDigest != v.BasisDigest {
		return false
	}
	// 复用执行侧对完整旧尝试和受阻凭据的核验，不用布尔状态代替回执。
	return p.executionID == v.ExecutionID && p.generation == v.Generation && p.blockID == v.BlockID &&
		v.CheckedBy(s.employee, p.reviewer.actor, p.reviewer.principal)
}

// partyCheck 仅复用接手时的原身份、自然人根和委托回避检查，不转移已批经办权。
func (q exitReplacementReview) partyCheck(person exitParty) takeoverInput {
	s := q.duty.current
	return takeoverInput{
		current: takeoverLease{owner: s.submitter}, employee: s.employee,
		candidate: person.actor, principal: person.principal, aliases: q.duty.aliases, historyVerified: q.historyVerified,
	}
}

// separateSubmitter 原成员换绑、原委托人改用本人账号均不能成为独立的新办理方。
func (q exitReplacementReview) separateSubmitter(check takeoverInput) bool {
	s := q.duty.current
	return check.independent() && check.candidate.MemberID != s.submitter.MemberID &&
		(s.principal == "" || !check.includesParty(s.principal))
}

// outsideOriginal 独立核实和批准均不得由原办理人、历次提出人或其委托人签署。
func (q exitReplacementReview) outsideOriginal(check takeoverInput) bool {
	return q.separateSubmitter(check) && keys(q.handlers...) && !check.includesParty(q.handlers...)
}

// separateExitParty 两方实际绑定及委托链均须分离，同人换号也须回避。
func separateExitParty(check takeoverInput, other exitParty) bool {
	return check.candidate.BindingID != other.actor.BindingID && check.candidate.MemberID != other.actor.MemberID &&
		!check.includesParty(other.actor.PersonKey) && (other.principal == "" || !check.includesParty(other.principal))
}
