// 接手只产生经办变更和撤权指令。合成快照不连接仓储，不代办审批或到岗。
package perstore

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0016TakeoverEligibility 校验同一接手判定的白名单、授权、回避和失效范围。
func TestPER0016TakeoverEligibility(t *testing.T) {
	// 每个许可场景都要逐项核对交接职责和原资格失效范围。
	for _, c := range takeoverAllowedCases() {
		t.Run(c.name, func(t *testing.T) { checkTakeoverAllowed(t, c) })
	}
	// 每个拒绝场景均不得产生任何可执行的变更。
	for _, group := range [][]takeoverDenial{takeoverStages(), takeoverMismatches(), takeoverAccess(), takeoverHistory(), takeoverVersions()} {
		// 从独立的合成快照开始，防止串用前一个用例的参与记录。
		for _, c := range group {
			t.Run(c.name, func(t *testing.T) { checkTakeoverDenied(t, c) })
		}
	}
}

// takeoverFixture 合成由当前有权的处置人核实原经办离职后的待核验单。
func takeoverFixture() takeoverInput {
	// 复用草稿原人的成员、绑定和自然人键，保留旧经办与填写代次。
	old := takeoverLease{owner: perDraftActor(), version: 5, ownerEpoch: 2, fillEpoch: 7}
	return takeoverInput{
		current: old, expected: old, candidate: flow.Actor{MemberID: 8, BindingID: 12, PersonKey: "P8"},
		kind: "entry", stage: "VERIFY", approval: "DRAFT", fillMode: "SELF",
		cause: "LEFT", authorized: true, qualified: true, conflictScope: true,
		// 参与记录包括关联改期的实际批准人及委托人，原身份仍保留。
		changeClear: true, outcomeKnown: true, historyVerified: true, employee: "P1",
		approvers: []string{"P2", "P3", "P4", "P5"}, reviewers: []string{"P6"},
		aliases: map[string]string{"oldEmployee": "P1", "oldPrincipal": "P5", "oldOwner": "P7"},
	}
}

// takeoverAllowed 列明可信审批结果对应的进度和唯一可移交职责。
type takeoverAllowed struct {
	name     string // 验收子项。
	kind     string // 原单种类。
	stage    string // 当前业务进度。
	approval string // 最近一次相关审批状态。
	mode     string // 原填写方式。
	cause    string // 已核实的换人事由。
	duty     string // 预期经办职责。
	writer   bool   // 是否改绑可编辑稿的代录人。
	recheck  bool   // 是否须复查原批准资格。
}

// takeoverAllowedCases 覆盖待发起至待到岗、异动离职待提交和合法结束审批的路径。
func takeoverAllowedCases() []takeoverAllowed {
	return []takeoverAllowed{
		// 本人填写始终留给员工，只有可编辑的代录稿随经办换绑。
		{"入职待发起", "entry", "START", "DRAFT", "NONE", "LEFT", "CONTINUE", false, false},
		{"本人待填写", "entry", "FILL", "DRAFT", "SELF", "DISABLED", "CONTINUE", false, false},
		{"代录待核验", "entry", "VERIFY", "DRAFT", "PROXY", "REBOUND", "CONTINUE", true, false},
		{"跨范围待补交", "entry", "SUPPLEMENT", "DRAFT", "SELF", "CROSS_SCOPE", "CONTINUE", false, false},
		{"合法退回保留代录", "entry", "RETURNED", "RETURNED", "PROXY", "SCOPE_LOST", "CONTINUE", true, false},
		{"合法撤回待核验", "entry", "VERIFY", "WITHDRAWN", "SELF", "LEFT", "CONTINUE", false, false},
		// 到岗前不继承亲验、填实际日、执行或原代录权，离职停用不触发重审。
		{"离职待到岗", "entry", "ARRIVAL", "APPROVED", "PROXY", "LEFT", "VERIFY_ONLY", false, false},
		{"停用待到岗", "entry", "ARRIVAL", "APPROVED", "SELF", "DISABLED", "VERIFY_ONLY", false, false},
		{"换绑待到岗", "entry", "ARRIVAL", "APPROVED", "SELF", "REBOUND", "VERIFY_ONLY", false, true},
		{"失权待到岗", "entry", "ARRIVAL", "APPROVED", "SELF", "SCOPE_LOST", "VERIFY_ONLY", false, true},
		// 异动和离职只能移交待提交的经办职责。
		{"异动待提交", "transfer", "SUBMIT", "DRAFT", "NONE", "LEFT", "CONTINUE", false, false},
		{"异动已退回", "transfer", "SUBMIT", "RETURNED", "NONE", "LEFT", "CONTINUE", false, false},
		{"离职已撤回", "exit", "SUBMIT", "WITHDRAWN", "NONE", "LEFT", "CONTINUE", false, false},
	}
}

// checkTakeoverAllowed 用完整增量证明旧资格作废，接手不包含对原单、原件或参与历史的覆盖。
func checkTakeoverAllowed(t *testing.T, c takeoverAllowed) {
	q := takeoverFixture()
	q.kind, q.stage, q.approval, q.fillMode, q.cause = c.kind, c.stage, c.approval, c.mode, c.cause
	// 已回到可办理进度的原单须有独立的合法结束依据。
	q.releaseVerified = c.approval == "RETURNED" || c.approval == "WITHDRAWN"
	want := takeoverDelta{
		revoke: q.current, next: takeoverLease{owner: q.candidate, version: 6, ownerEpoch: 3, fillEpoch: 8},
		transferWriter: c.writer,
	}
	// 核实职责和执行前原经办复核均调用实际业务判定。
	if q.duty() != c.duty || (q.stage == "ARRIVAL" && !per.ExcusedEntryOwner(q.cause)) != c.recheck {
		t.Fatal("交接职责或原经办复核条件不符")
	}
	// 先验本人办理，再验代理原先核过同名时须整组重核，并保留委托链。
	assertTakeover(t, q, want, nil)
	q.principal, want.principal, want.recheckNames = "P6", "P6", true
	assertTakeover(t, q, want, nil)
	// 接手人本人曾经核对同名，也要换人重核。
	q.reviewers[0], q.principal, want.principal = "P8", "", ""
	assertTakeover(t, q, want, nil)
}

// assertTakeover 核对完整输出并独立留存参与事实，防止写入输入切片或映射。
func assertTakeover(t *testing.T, q takeoverInput, want takeoverDelta, wantErr error) {
	t.Helper()
	// 额外复制引用类型，保证可以发现对原事实的就地修改。
	before := q
	before.approvers, before.reviewers, before.aliases = slices.Clone(q.approvers), slices.Clone(q.reviewers), maps.Clone(q.aliases)
	got, err := decideTakeover(q)
	// 逐项核对拒绝原因和结果，拒绝时要求整个增量为零值。
	if err != wantErr || got != want {
		t.Fatalf("接手结果 %+v, %v，期望 %+v, %v", got, err, want, wantErr)
	}
	// 成功和失败均不能改动原填写模式、参与人或别名。
	if !reflect.DeepEqual(before, q) {
		t.Fatal("接手修改了原单事实")
	}
}

// takeoverDenial 只改变一个业务前提，按固定流程的拒绝原因验收。
type takeoverDenial struct {
	name  string               // 被拒场景。
	alter func(*takeoverInput) // 由合法快照构造反例。
	err   error                // 预期拒绝原因。
}

// checkTakeoverDenied 拒绝时连撤销旧权限的指令也不能下发。
func checkTakeoverDenied(t *testing.T, c takeoverDenial) {
	q := takeoverFixture()
	c.alter(&q)
	assertTakeover(t, q, takeoverDelta{}, c.err)
}

// takeoverStages 区分已结束的审批与仅改了页面进度的在审单。
func takeoverStages() []takeoverDenial {
	return []takeoverDenial{
		// 原单、改期和待查结果必须全部允许移交。
		{"审批中", func(q *takeoverInput) { q.approval = "PENDING" }, flow.ErrState},
		{"审批受阻", func(q *takeoverInput) { q.approval = "BLOCKED" }, flow.ErrState},
		{"改期在审", func(q *takeoverInput) { q.changeClear = false }, flow.ErrState},
		{"结果未知只回查", func(q *takeoverInput) { q.outcomeKnown = false }, flow.ErrState},
		{"冒用退回进度", func(q *takeoverInput) { q.stage = "RETURNED" }, flow.ErrState},
		{"退回缺合法依据", func(q *takeoverInput) { q.stage, q.approval = "RETURNED", "RETURNED" }, flow.ErrState},
		{"撤回缺合法依据", func(q *takeoverInput) { q.approval = "WITHDRAWN" }, flow.ErrState},
		{"已作废", func(q *takeoverInput) { q.approval = "VOID" }, flow.ErrState},
		{"退回误作撤回", func(q *takeoverInput) { q.approval, q.releaseVerified = "RETURNED", true }, flow.ErrState},
		{"待发起已有填写人", func(q *takeoverInput) { q.stage = "START" }, flow.ErrState},
	}
}

// takeoverMismatches 终态、进度与审批状态错配都不能进入许可集合。
func takeoverMismatches() []takeoverDenial {
	return []takeoverDenial{
		// 已到岗或批准未生效时，绝不能冒用先前身份。
		{"已确认到岗", func(q *takeoverInput) { q.stage, q.approval, q.confirmed = "ARRIVAL", "APPROVED", true }, flow.ErrState},
		{"待到岗未批", func(q *takeoverInput) { q.stage = "ARRIVAL" }, flow.ErrState},
		{"已批异动", func(q *takeoverInput) {
			q.kind, q.stage, q.fillMode, q.approval = "transfer", "SUBMIT", "NONE", "APPROVED"
		}, flow.ErrState},
		{"已批离职", func(q *takeoverInput) { q.kind, q.stage, q.fillMode, q.approval = "exit", "SUBMIT", "NONE", "APPROVED" }, flow.ErrState},
		// 其他种类、环节和错误填写方式也不在许可集合。
		{"异动越阶段", func(q *takeoverInput) { q.kind, q.fillMode = "transfer", "NONE" }, flow.ErrState},
		{"已取消", func(q *takeoverInput) { q.stage = "CANCELLED" }, flow.ErrState},
		{"未知业务", func(q *takeoverInput) { q.kind, q.stage, q.fillMode = "other", "SUBMIT", "NONE" }, flow.ErrState},
		{"未知填写方式", func(q *takeoverInput) { q.fillMode = "OTHER" }, flow.ErrState},
	}
}

// takeoverAccess 不允许无事由换人、越权、冒用另一账号或委托自己。
func takeoverAccess() []takeoverDenial {
	return []takeoverDenial{
		// 事由、处置权与接手资格均由服务端核实。
		{"原人可正常办理", func(q *takeoverInput) { q.cause = "" }, flow.ErrForbidden},
		{"未知事由", func(q *takeoverInput) { q.cause = "OTHER" }, flow.ErrForbidden},
		{"处置人失权", func(q *takeoverInput) { q.authorized = false }, flow.ErrForbidden},
		{"接手人缺办理或资料权", func(q *takeoverInput) { q.qualified = false }, flow.ErrForbidden},
		{"未覆盖查重范围", func(q *takeoverInput) { q.cause, q.conflictScope = "CROSS_SCOPE", false }, flow.ErrForbidden},
		// 经办身份必须另有其人，代理同样受限。
		{"原人换号", func(q *takeoverInput) { q.candidate.PersonKey = "oldOwner" }, flow.ErrForbidden},
		{"原经办委托", func(q *takeoverInput) { q.principal = "P7" }, flow.ErrForbidden},
		{"复用原绑定", func(q *takeoverInput) { q.candidate.BindingID = q.current.owner.BindingID }, flow.ErrForbidden},
		{"接手人缺成员", func(q *takeoverInput) { q.candidate.MemberID = 0 }, flow.ErrForbidden},
		{"接手人缺绑定", func(q *takeoverInput) { q.candidate.BindingID = 0 }, flow.ErrForbidden},
		{"员工本人", func(q *takeoverInput) { q.candidate.PersonKey = "P1" }, flow.ErrForbidden},
		{"员工委托", func(q *takeoverInput) { q.principal = "oldEmployee" }, flow.ErrForbidden},
		{"自己委托自己", func(q *takeoverInput) { q.principal = "P8" }, flow.ErrForbidden},
	}
}

// takeoverHistory 核对原单、关联改期的批准人、代理与核准别名。
func takeoverHistory() []takeoverDenial {
	return []takeoverDenial{
		// 已批准一方的实际人和委托人都不能换边经办。
		{"原单批准人", func(q *takeoverInput) { q.candidate.PersonKey = "P2" }, flow.ErrForbidden},
		{"原单批准委托人", func(q *takeoverInput) { q.principal = "P3" }, flow.ErrForbidden},
		{"改期批准人", func(q *takeoverInput) { q.candidate.PersonKey = "P4" }, flow.ErrForbidden},
		{"改期批准委托人别名", func(q *takeoverInput) { q.principal = "oldPrincipal" }, flow.ErrForbidden},
		{"原批准人合并", func(q *takeoverInput) { q.aliases["P2"] = "P8" }, flow.ErrForbidden},
		// 无法还原完整参与身份时不放行。
		{"参与事实未核全", func(q *takeoverInput) { q.historyVerified = false }, flow.ErrForbidden},
		{"原人身份不可还原", func(q *takeoverInput) { q.current.owner.PersonKey, q.expected.owner.PersonKey = "", "" }, flow.ErrForbidden},
		{"缺员工身份", func(q *takeoverInput) { q.employee = "" }, flow.ErrForbidden},
		{"缺批准人身份", func(q *takeoverInput) { q.approvers[0] = "" }, flow.ErrForbidden},
		{"缺核对人身份", func(q *takeoverInput) { q.reviewers[0] = "" }, flow.ErrForbidden},
		{"已批缺批准人", func(q *takeoverInput) { q.stage, q.approval, q.approvers = "ARRIVAL", "APPROVED", nil }, flow.ErrForbidden},
		{"别名成环", func(q *takeoverInput) { q.aliases["P5"] = "oldPrincipal" }, flow.ErrForbidden},
	}
}

// takeoverVersions 旧窗口或代次越界时不得部分推进经办或填写资格。
func takeoverVersions() []takeoverDenial {
	return []takeoverDenial{
		// 旧窗口须同时匹配当前经办绑定及三项版本。
		{"旧经办绑定", func(q *takeoverInput) { q.expected.owner.BindingID++ }, flow.ErrConflict},
		{"原单已变", func(q *takeoverInput) { q.expected.version++ }, flow.ErrConflict},
		{"经办已换", func(q *takeoverInput) { q.expected.ownerEpoch++ }, flow.ErrConflict},
		{"填写已换", func(q *takeoverInput) { q.expected.fillEpoch++ }, flow.ErrConflict},
		// 正数边界和溢出均不产生新的有效资格。
		{"空版本", func(q *takeoverInput) { q.current.version = 0 }, flow.ErrInvalid},
		{"版本溢出", func(q *takeoverInput) { q.current.version = math.MaxInt64 }, flow.ErrInvalid},
		{"经办代次溢出", func(q *takeoverInput) { q.current.ownerEpoch = math.MaxInt64 }, flow.ErrInvalid},
		{"填写代次溢出", func(q *takeoverInput) { q.current.fillEpoch = math.MaxInt64 }, flow.ErrInvalid},
	}
}
