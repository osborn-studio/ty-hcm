// 仅验证当前离职安排的办理资格与替代条件，不更改原批准或执行记录。
package perstore

import (
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// party0054 按已核准的成员、绑定和人员键生成独立办理人。
func party0054(id uint32, person string) exitParty {
	return exitParty{actor: flow.Actor{MemberID: id, BindingID: int64(id) + 10, PersonKey: person}, authorized: true}
}

// duty0054 甲的旧确认已办结，当前为乙提交并由丙批准的延后恢复安排。
func duty0054() exitDuty {
	s := per.ExitSchedule{Tenant: 1, Employment: "job", State: "PENDING", LastDay: "2026-12-31", Zone: "Asia/Shanghai"}
	current := exitSource{
		arrangement: per.ExitArrangement{ExitSchedule: s, RevisionID: 41, CutoffEpoch: 2, SubmitBindingID: 12},
		company:     "company", employee: "staff", submitter: party0054(2, "乙").actor,
		effect: flow.Effect{TenantID: 1, BookID: 3, HandlerCode: "PER_TERM", InstructionKey: "work-41",
			EffectKey: "exit-41", InputDigest: strings.Repeat("a", 64)},
		basisDigest: strings.Repeat("b", 64),
	}
	// 上海当地次月一日零点，截止已过。
	return exitDuty{current: current, checkedBinding: 12, entitlement: "ACTIVE",
		at: time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC), aliases: map[string]string{"员工旧键": "staff"}}
}

// TestPER0054ConfirmCurrent 只认本次有效安排的提交人原绑定和现权，不依赖甲或丙的现权。
func TestPER0054ConfirmCurrent(t *testing.T) {
	q, actor := duty0054(), party0054(4, "确认人")
	if !q.canConfirm(q.current, actor) {
		t.Fatal("恢复后应按乙的现权确认")
	}
	// 失权的确认人可以另换，确认权不代替乙的原提交资格。
	actor.authorized = false
	if q.canConfirm(q.current, actor) || !q.canConfirm(q.current, party0054(5, "另一个确认人")) {
		t.Fatal("确认应按实际点击者分别核权")
	}
	for _, entitlement := range []string{"UNKNOWN", "TEMPORARY_LOSS", "RECOVERABLE_BINDING", "PERMANENT_LOSS"} {
		q.entitlement = entitlement
		if q.canConfirm(q.current, party0054(5, "另一个确认人")) {
			t.Fatalf("能绕过现行提交人资格 %s", entitlement)
		}
	}
}

// TestPER0054ConfirmMismatch 旧单、换绑、截止未到、替代在办和本人均不得确认。
func TestPER0054ConfirmMismatch(t *testing.T) {
	for name, change := range map[string]func(*exitDuty, *exitParty){
		"旧修订":    func(q *exitDuty, _ *exitParty) { q.current.arrangement.RevisionID++ },
		"旧截止":    func(q *exitDuty, _ *exitParty) { q.current.arrangement.CutoffEpoch++ },
		"仅新绑定有权": func(q *exitDuty, _ *exitParty) { q.checkedBinding = 21 },
		"本人换号":   func(_ *exitDuty, a *exitParty) { a.actor.PersonKey = "员工旧键" },
		"本人委托":   func(_ *exitDuty, a *exitParty) { a.principal = "staff" },
		"替代在办":   func(q *exitDuty, _ *exitParty) { q.busy.Replacement = true },
		"结果未知":   func(q *exitDuty, _ *exitParty) { q.busy.Unknown = true },
		"当天未过":   func(q *exitDuty, _ *exitParty) { q.at = q.at.Add(-time.Nanosecond) },
	} {
		// 保留原确认请求所据版本，仅改锁内核实的单项事实。
		q, a := duty0054(), party0054(4, "确认人")
		before := q.current
		change(&q, &a)
		if q.canConfirm(before, a) {
			t.Errorf("%s 不应允许确认", name)
		}
	}
}

// replacement0054 当前提交人永久失权，原指令已独立核实未办。
func replacement0054() exitReplacementReview {
	d := duty0054()
	d.entitlement = "PERMANENT_LOSS"
	p := exitReplacement{source: d.current, reviewer: party0054(6, "核实者"), applicant: party0054(7, "新经办"),
		lossRef: "proof", executionID: 21, generation: 2, blockID: 16}
	// 未向业务侧投递过，仍要留下核查依据。
	e := flow.Execution{Identity: d.current.effect, Version: 3, State: "BLOCKED", InitiatorKey: "乙",
		IssueCode: "PER_IDENTITY_LOST", EvidenceRef: "proof", DueAt: d.at}
	proof := flow.ExitExecutionProof{Business: "EXIT", Original: e, Unapplied: true,
		RevisionID: 41, Generation: 2, BlockID: 16, ExecutionID: 21, BasisDigest: d.current.basisDigest}
	return exitReplacementReview{
		duty: d, proposal: p, proof: proof, required: true, historyVerified: true,
		handlers: []string{"甲", "乙", "改期提出人"}, otherReviewers: []string{"共同核实者"},
	}
}

// TestPER0054ReplaceCurrent 截止已过仍可按最新期限替代，本次替代在办后禁止另提。
func TestPER0054ReplaceCurrent(t *testing.T) {
	q := replacement0054()
	signed := q.proposal
	if !q.canSubmit() || q.canApprove(signed, party0054(8, "审批人")) {
		t.Fatal("应先提交替代，不允许对草稿直接批准")
	}
	// 已核实的独立者和经办人分开，新审批须另验资格。
	q.duty.busy.Replacement = true
	if q.canSubmit() || !q.canApprove(signed, party0054(8, "审批人")) {
		t.Fatal("只允许按已提交的当前替代审批")
	}
	// 原提交人恢复也不能与在办替代抢先确认，退回后才重核原资格。
	q.duty.entitlement = "ACTIVE"
	if q.canApprove(signed, party0054(8, "审批人")) || q.duty.canConfirm(signed.source, party0054(9, "确认人")) {
		t.Fatal("不能在恢复后继续替代或抢办原单")
	}
	q.duty.busy.Replacement = false
	if !q.duty.canConfirm(signed.source, party0054(9, "确认人")) {
		t.Fatal("结束替代后应能重查原单资格")
	}
}

// denyReplacement0054 同一不利事实在提出及最终批准时都须复核。
func denyReplacement0054(t *testing.T, cases map[string]func(*exitReplacementReview)) {
	t.Helper()
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			q := replacement0054()
			signed := q.proposal
			mutate(&q)
			if q.canSubmit() {
				t.Fatal("不满足替代提出条件")
			}
			// 待批准的同一替代与其他在办事项区分开。
			q.duty.busy.Replacement = true
			if q.canApprove(signed, party0054(8, "审批人")) {
				t.Fatal("最终同意前未重新核实替代条件")
			}
		})
	}
}

// TestPER0054ReplacementLoss 临时失权、可恢复换绑和旧核实结果均不能替代。
func TestPER0054ReplacementLoss(t *testing.T) {
	denyReplacement0054(t, map[string]func(*exitReplacementReview){
		"暂时失权":   func(q *exitReplacementReview) { q.duty.entitlement = "TEMPORARY_LOSS" },
		"可恢复换绑":  func(q *exitReplacementReview) { q.duty.entitlement = "RECOVERABLE_BINDING" },
		"已重新获权":  func(q *exitReplacementReview) { q.duty.entitlement = "ACTIVE" },
		"失权人不符":  func(q *exitReplacementReview) { q.duty.checkedBinding++ },
		"无失权凭据":  func(q *exitReplacementReview) { q.proposal.lossRef = "" },
		"无需继续执行": func(q *exitReplacementReview) { q.required = false },
		// 旧执行证明只能用于对应的原修订。
		"原单已确认": func(q *exitReplacementReview) { q.duty.current.arrangement.State = "CONFIRMED" },
		"旧执行":   func(q *exitReplacementReview) { q.proof.ExecutionID++ },
		"不同修订":  func(q *exitReplacementReview) { q.proof.RevisionID++ },
		"不同依据":  func(q *exitReplacementReview) { q.proof.BasisDigest = strings.Repeat("f", 64) },
		"未证明未办": func(q *exitReplacementReview) { q.proof.Unapplied = false },
		"原结果未知": func(q *exitReplacementReview) { q.proof.Original.State = "CHECKING" },
	})
}

// TestPER0054ReplacementExclusion 原单改动在先时不受理替代，不能更改原离职内容。
func TestPER0054ReplacementExclusion(t *testing.T) {
	denyReplacement0054(t, map[string]func(*exitReplacementReview){
		"改期或取消": func(q *exitReplacementReview) { q.duty.busy.Change = true },
		"更正":    func(q *exitReplacementReview) { q.duty.busy.Correction = true },
		"恢复执行":  func(q *exitReplacementReview) { q.duty.busy.Restore = true },
		"确认":    func(q *exitReplacementReview) { q.duty.busy.Confirmation = true },
		"关联待核":  func(q *exitReplacementReview) { q.duty.busy.Unknown = true },
		// 替代沿用同一个人、公司、内容和当前有效的最后工作日。
		"员工不同":  func(q *exitReplacementReview) { q.proposal.source.employee = "他人" },
		"另一公司":  func(q *exitReplacementReview) { q.proposal.source.company = "另一公司" },
		"另一雇佣":  func(q *exitReplacementReview) { q.proposal.source.arrangement.Employment = "其他工作" },
		"换内容":   func(q *exitReplacementReview) { q.proposal.source.effect.InputDigest = strings.Repeat("c", 64) },
		"改期已生效": func(q *exitReplacementReview) { q.duty.current.arrangement.LastDay = "2026-12-28" },
		"同日新截止": func(q *exitReplacementReview) { q.duty.current.arrangement.CutoffEpoch++ },
	})
}

// TestPER0054ReplacementParties 经办人不能参与本次核实，授权和既往人员关系均须查明。
func TestPER0054ReplacementParties(t *testing.T) {
	denyReplacement0054(t, map[string]func(*exitReplacementReview){
		"缺历史":    func(q *exitReplacementReview) { q.historyVerified = false },
		"核实人无权":  func(q *exitReplacementReview) { q.proposal.reviewer.authorized = false },
		"核实者曾经办": func(q *exitReplacementReview) { q.proposal.reviewer.principal = "改期提出人" },
		"核实人是本人": func(q *exitReplacementReview) { q.proposal.reviewer.principal = "员工旧键" },
		"经办无权限":  func(q *exitReplacementReview) { q.proposal.applicant.authorized = false },
		// 原人员键、委托和合并别名都须按核准根比较。
		"经办人自核": func(q *exitReplacementReview) { q.proposal.applicant = q.proposal.reviewer },
		"共同核实":  func(q *exitReplacementReview) { q.proposal.applicant.principal = "共同核实者" },
		"委托人核实": func(q *exitReplacementReview) { q.proposal.reviewer.principal = "新经办" },
		"别名代办":  func(q *exitReplacementReview) { q.duty.aliases["新经办"] = "核实者" },
		"仍是原人":  func(q *exitReplacementReview) { q.proposal.applicant.actor.PersonKey = "乙" },
		"员工本人":  func(q *exitReplacementReview) { q.proposal.applicant.principal = "员工旧键" },
	})
}

// TestPER0054ReplacementApproval 重新审批时回避本人、原新经办和历次关联提出人。
func TestPER0054ReplacementApproval(t *testing.T) {
	q := replacement0054()
	q.duty.busy.Replacement = true
	q.proposal.applicant.principal = "新经办委托人"
	signed := q.proposal
	for _, name := range []string{"甲", "乙", "员工旧键", "改期提出人", "新经办", "新经办委托人"} {
		a := party0054(8, "审批人")
		a.principal = name
		if q.canApprove(signed, a) || q.canApprove(signed, party0054(9, name)) {
			t.Errorf("未回避 %s", name)
		}
	}
	// 当前审批资格和原失权依据要重新核实。
	a := party0054(8, "审批人")
	a.authorized = false
	if q.canApprove(signed, a) {
		t.Fatal("无权批准")
	}
	q.proposal.lossRef = "另一份失权依据"
	if q.canApprove(signed, party0054(9, "审批人")) {
		t.Fatal("不得沿用旧核实依据批准")
	}
}

// TestPER0054OriginalParty 原单提交人的委托来源和原成员换绑均不能成为另一位经办。
func TestPER0054OriginalParty(t *testing.T) {
	denyReplacement0054(t, map[string]func(*exitReplacementReview){
		"原委托人转为新经办": func(q *exitReplacementReview) {
			q.duty.current.principal = "原委托人"
			q.proposal.source = q.duty.current
			q.duty.aliases["新经办"] = "原委托人"
		},
		// 原账号更换绑定也不能成为其他经办或独立核实人。
		"同成员换绑经办": func(q *exitReplacementReview) {
			q.proposal.applicant.actor.MemberID = q.duty.current.submitter.MemberID
		},
		"同成员换绑核实": func(q *exitReplacementReview) {
			q.proposal.reviewer.actor.MemberID = q.duty.current.submitter.MemberID
		},
	})
}

// TestPER0054NewResponsibility 再改期保留原责任，替代获批后只可按替代提交人确认。
func TestPER0054NewResponsibility(t *testing.T) {
	q := replacement0054()
	old := q.duty.current
	// 改期已生效的最新安排，失权责任仍在乙。
	q.duty.current.arrangement.LastDay = "2026-12-28"
	q.duty.current.arrangement.CutoffEpoch++
	q.duty.current.basisDigest = strings.Repeat("c", 64)
	q.proposal.source = q.duty.current
	q.proof.BasisDigest = q.duty.current.basisDigest
	if !q.canSubmit() || q.proposal.source.submitter != old.submitter {
		t.Fatal("改期后只能按新日期和乙的原资格替代")
	}
	// 仅模拟另立的已批准修订，不执行批准、封存或停权。
	next := q.duty.current
	next.arrangement.RevisionID++
	next.submitter = q.proposal.applicant.actor
	next.arrangement.SubmitBindingID = next.submitter.BindingID
	next.effect.InstructionKey, next.effect.EffectKey = "work-42", "exit-42"
	verifyNextDuty0054(t, q.duty, next)
}

// verifyNextDuty0054 旧绑定有权不能使新安排可办，只有新提交人原绑定才可。
func verifyNextDuty0054(t *testing.T, d exitDuty, next exitSource) {
	t.Helper()
	previous := d.current
	d.current, d.entitlement = next, "ACTIVE"
	a := party0054(8, "确认人")
	if d.canConfirm(next, a) {
		t.Fatal("以原提交人资格代替新责任人")
	}
	d.checkedBinding = next.submitter.BindingID
	if d.canConfirm(previous, a) || !d.canConfirm(next, a) {
		t.Fatal("未排除原安排或未转向替代单提交人")
	}
}
