// 已确认离职的延后和撤销从最新结果出发，只生成一次事务所需的判定。
package perstore

import (
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// exitIssue 由服务端持锁取得的受理、修订及独立执行身份。
type exitIssue struct {
	caseID      int64       // 业务单号。
	revisionID  int64       // 不可改写的冻结修订。
	executionID int64       // 独立执行记录。
	acceptance  string      // 受理号。
	effect      flow.Effect // 原执行指令与摘要。
}

// valid 每份冻结受理都必须可以独立定位到企业、账套和执行。
func (n exitIssue) valid() bool {
	e := n.effect
	return n.caseID > 0 && n.revisionID > 0 && n.executionID > 0 && keys(n.acceptance, e.InstructionKey, e.EffectKey) &&
		e.TenantID > 0 && e.BookID > 0 && e.HandlerCode == "PER_TERM" && digestText.MatchString(e.InputDigest)
}

// separate 新离职的单、修订、指令与受理号均不得与旧离职或更正混用。
func (n exitIssue) separate(old exitIssue) bool {
	return n.effect.TenantID == old.effect.TenantID && n.effect.BookID == old.effect.BookID &&
		n.caseID != old.caseID && n.revisionID != old.revisionID && n.executionID != old.executionID &&
		n.acceptance != old.acceptance && n.effect.InstructionKey != old.effect.InstructionKey && n.effect.EffectKey != old.effect.EffectKey
}

// exitConfirmed 只有最新已离职结果可以再更正，不能只比对最后工作日。
type exitConfirmed struct {
	source  exitSource // 已办理的有效安排及其原始身份。
	issue   exitIssue  // 原受理及执行依据。
	receipt string     // 该工作最近一次确认或历史更正的办结证明。
}

// exitRestoreBasis 包含原件之外的核查结论，不承载资料原文。
type exitRestoreBasis struct {
	day              string // 本次核查的属地日。
	scope            string // 涉及公司、工作和恢复后所需权限范围的版本引用。
	materials        string // 当前资料版本与沿用结论的证据引用。
	card             string // 已核清可沿用的现卡引用，确无现卡时为空。
	includesRecovery bool   // 是否已按恢复在职核验全部范围。
}

// exitCorrection 请求与冻结依据分离。批准后不能更换责任人和原确认。
type exitCorrection struct {
	original    exitConfirmed    // 所依据的最新确认。
	change      exitIssue        // 更正的独立受理。
	last        string           // 新末日，只有撤销允许为空。
	revoke      bool             // 已明确核准撤销离职。
	basis       exitRestoreBasis // 提交、补核或批准所采用的核查依据。
	submitter   exitParty        // 本次更正提交人及其委托身份。
	approver    exitParty        // 这次独立批准人及委托身份。
	approvalRef string           // 这次批准采用的独立核查凭据。
	rule        flow.Basis       // 冻结的审批规则和更正内容。
}

// exitRestoreRight 现权来自完整的公司和门店范围，不能用另一人的资格补足。
type exitRestoreRight struct {
	party exitParty // 还原原人和原绑定后的本次更正资格。
	exit  bool      // 相应的离职办理或审批权。
	state string    // 原身份有效、临时失权或已核实永久失权。
}

// exitRestoreView 在各阶段和每次续办锁内重新批量加载。
type exitRestoreView struct {
	current         exitConfirmed       // 锁内重读的最新确认。
	at              time.Time           // 数据库实际办理时刻。
	stage           string              // 提交、批准、实际执行或恢复受阻后的续办。
	execution       flow.Execution      // 已批更正的原执行，结果未明不得重复写。
	dates           per.ExitDateBasis   // 原雇佣的自然期间、最新变动和锁期。
	basis           exitRestoreBasis    // 本次按实际业务日和全部公司重新核对的依据。
	submitter       exitRestoreRight    // 本次提交人原身份及现权。
	approver        exitRestoreRight    // 对应审批人原身份及现权。
	historyVerified bool                // 经办和提出人历史及代理已查全。
	handlers        []string            // 历次经办人、提出人及其委托人。
	aliases         map[string]string   // 已批准的自然人根映射。
	changed         bool                // 实际申请内容需要变动，不能通过补记核查修改。
	conflict        string              // 同公司重入、合拆、调入、名单或其他在办冲突。
	primary         orgfacts.Assignment // 原工作截止前最后一段主岗。
	occupancy       string              // 原主岗实际占用或已核准免占。
	capacity        orgfacts.Period     // 编制接口已核实可补足的新增实占和保留期间。
	impactsEntry    bool                // 是否改变另一公司入职所用依据。
	otherEntry      string              // 受影响入职当前所处阶段。
	otherCardReview bool                // 已有按旧范围进行的核卡待办。
	sealed          bool                // 已封闭材料须在恢复后另补。
	fresh           exitIssue           // 延后回待离职时预分配的独立身份。
}

// exitRestoreDecision 仅 APPLY 有一组可写结果。终止核验按原指令另行处置。
type exitRestoreDecision struct {
	action string            // 继续、暂停、回查、核实终止或整笔办理。
	write  *exitRestoreWrite // 更正与另立新安排只能共同提交。
}

// decide 先分流旧执行的重放和未知结果，再查最新原件，旧页不得回写新安排。
func (q exitCorrection) decide(v exitRestoreView) exitRestoreDecision {
	if action := q.progress(v); action != "" {
		return exitRestoreDecision{action: action}
	}
	// 截止取雇佣属地的自然日。重读资料也必须属于本次业务日。
	status, err := q.original.source.arrangement.At(v.at)
	if err != nil || !status.OffRoster || !q.matches(v, status.Until) {
		return exitRestoreDecision{action: "REJECT"}
	}
	today := v.at.In(status.Cutoff.Location()).Format(time.DateOnly)
	if v.basis.day != today || v.basis.includesRecovery != (q.revoke || q.last >= today) {
		return exitRestoreDecision{action: "REJECT"}
	}
	// 只在真正办理时产出可写结果，审批和送审时仅核准资格与范围。
	if action := q.review(v); action != "" {
		return exitRestoreDecision{action: action}
	}
	return q.plan(v, status.Until)
}

// progress 已有结果只按原指令查证，不能据本次身份变化重新建立安排。
func (q exitCorrection) progress(v exitRestoreView) string {
	switch v.stage {
	case "SUBMIT", "APPROVE":
		if v.execution == (flow.Execution{}) {
			return ""
		}
	case "EXECUTE", "RESUME":
		if !q.change.valid() || v.execution.Identity != q.change.effect || v.execution.InitiatorKey != q.submitter.actor.PersonKey {
			return "REJECT"
		}
		// 查明两项的原结果之前，既不重投也不能终止。
		switch v.execution.State {
		case "CHECKING":
			return "CHECK"
		case "APPLIED", "TERMINATED":
			return "REPLAY"
		case "READY", "BLOCKED":
			return ""
		}
	}
	return "REJECT"
}

// matches 查最新结果、原工作末段和合法的更正方向，不允许从待确认或旧版重新提出。
func (q exitCorrection) matches(v exitRestoreView, until string) bool {
	c, s, a := q.original, q.original.source, v.primary
	if v.current != c || s.arrangement.State != "CONFIRMED" || !c.issue.valid() || c.issue.effect != s.effect || !keys(c.receipt, s.company, s.employee) {
		return false
	}
	// 离职更正需要原主岗和原雇佣，不能从兼岗或另一份同人工作重建。
	if a.TenantID != s.arrangement.Tenant || a.TenantID != s.effect.TenantID || a.Employment != s.arrangement.Employment || a.Person != s.employee {
		return false
	}
	return v.validPrimary(until) && q.direction(s)
}

// validPrimary 恢复必须能追溯到原工作的最后一个有效主岗期间。
func (v exitRestoreView) validPrimary(until string) bool {
	a := v.primary
	_, _, err := per.BusinessDates(a.Period, false)
	return err == nil && a.Kind == "PRIMARY" && keys(a.Segment) && a.Period.Until == until && a.Revision > 0 && a.Period.From >= v.dates.First
}

// direction 延后必须严格晚于原末日，撤销不得夹带另一份截止。
func (q exitCorrection) direction(s exitSource) bool {
	a := s.arrangement
	if a.RevisionID != q.original.issue.revisionID || a.CutoffEpoch < 1 || a.SubmitBindingID <= 0 || a.SubmitBindingID != s.submitter.BindingID {
		return false
	}
	if q.revoke {
		return q.last == ""
	}
	_, err := per.BusinessPeriod(q.last, q.last)
	return err == nil && q.last > a.LastDay
}
