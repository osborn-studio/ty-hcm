// 用合成原单核对单次退审与另开新稿，不连接数据库或执行审批写入。
package perstore

import (
	"errors"
	"math"
	"reflect"
	"testing"

	// 复用原单、修订和审批判定中的值类型。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// revisionExample 保存同一时刻的合成原单和已核权动作。
type revisionExample struct {
	guard  revisionGuard // 锁内所见的当前单据、冻结修订和现经办人。
	action flow.Decision // 当前窗口提交的动作及服务端复核结果。
}

// revisionSample 复用建档样本，补齐已送审依据，现经办与原提交人刻意不同。
func revisionSample() revisionExample {
	row, original := perDraftRow(), perDraftActor()
	// 冻结原件和提交身份，后续动作不能覆盖这些依据。
	rule, binding, accepted, at := int64(13), original.BindingID, "PER-sample", perDraftNow
	row.FlowRuleID, row.SubmitterBindingID, row.AcceptNo, row.SubmittedAt = &rule, &binding, &accepted, &at
	row.Snapshot, row.ApprovalState = append(row.Snapshot, perDraftOriginal...), "PENDING"
	// 原单当前指针与目标修订一致，二者行版本独立。
	record := &ent.HcmCase{ID: row.CaseID, TenantID: row.TenantID, BookID: row.BookID, BusinessCode: "PER", CurrentNo: 1, Version: 6}
	reviewer := flow.Actor{MemberID: 12, BindingID: 20, PersonKey: "reviewer"}
	v := flow.Revision{Number: 1, Version: row.Version, State: row.ApprovalState, Owner: original, Submitter: original,
		Frozen: flow.Basis{RuleID: rule, Steps: 2, Digest: "basis", EffectiveAt: at}, Step: 2, Generation: 3, Assignee: reviewer}
	// 接手不改变原经办及提交绑定。
	current := flow.Actor{MemberID: 8, BindingID: 21, PersonKey: "current"}
	g := revisionGuard{record: record, row: row, currentID: row.ID, progress: v, owner: current}
	return revisionExample{guard: g, action: revisionReturn(v)}
}

// revisionReturn 为当前审批人构造一份重新核过资格的退回决定。
func revisionReturn(v flow.Revision) flow.Decision {
	person := v.Assignee
	// 路由使用原单所在企业及账套，审批人与经办人独立。
	candidate := flow.Candidate{Principal: person, Assignee: person, PrincipalAllowed: true, AssigneeAllowed: true}
	route := flow.Resolution{TenantID: 1, BookID: 1, BusinessCode: "PER", ScopeKey: "store", NodeCode: "approve",
		At: perDraftNow, Candidates: []flow.Candidate{candidate}}
	// 退回理由两侧空白应由固定审批流程清理。
	return flow.Decision{Action: "RETURN", Authorized: true, Actor: person, Route: route, Reason: " 补交材料 ",
		Number: v.Number, ExpectedVersion: v.Version, Generation: v.Generation}
}

// withdraw 由原提交绑定撤回，现经办不继承这项资格。
func (x *revisionExample) withdraw() {
	x.action.Action, x.action.Actor, x.action.Reason = "WITHDRAW", x.guard.progress.Submitter, ""
	// 撤回不使用独立处置标志或审批人的候选资料。
	x.action.Exceptional = false
	x.action.Route = flow.Resolution{}
}

// block 模拟冻结规则下的审批人全部失效。
func (x *revisionExample) block() {
	x.guard.row.ApprovalState, x.guard.progress.State = "BLOCKED", "BLOCKED"
	x.guard.progress.Assignee, x.guard.progress.IssueCode = flow.Actor{}, "FLOW_NO_APPROVER"
	// 独立处置人按原规则重查后仍然无人。
	x.action.Actor = flow.Actor{MemberID: 15, BindingID: 24, PersonKey: "independent"}
	x.action.Action, x.action.Exceptional, x.action.Reason = "EXCEPTION_RETURN", true, "重查无人"
	x.action.Route.Candidates = nil
}

// renumber 把原单、提交修订和页面一并推进，已有前序行不能当成本次新稿的直接前序。
func (x *revisionExample) renumber(n int32) {
	prev := int64(4)
	x.guard.row.PreviousID, x.guard.record.CurrentNo = &prev, n
	x.guard.row.RevisionNo, x.guard.progress.Number, x.action.Number = n, n, n
}

// revisionCheck 用独立样本比对所有输入，包括原载荷、快照、待办、前序指针和路由。
func revisionCheck(t *testing.T, change func(*revisionExample), want error) (revisionGuard, revisionChange) {
	t.Helper()
	in, before := revisionSample(), revisionSample()
	// 同样变更两份合成输入，避免浅拷贝掩盖指针或切片原地修改。
	change(&in)
	change(&before)
	out, err := in.guard.redraft(in.action)
	// 任一拒绝都不得带回可用的部分结果。
	if !errors.Is(err, want) || (want != nil && out != (revisionChange{})) {
		t.Fatalf("判定错误为 %v，预期 %v，返回 %+v", err, want, out)
	}
	// 成功也只能返回迁移建议。
	if !reflect.DeepEqual(in, before) {
		t.Fatal("判定改动了原单、冻结修订或决定")
	}
	return before.guard, out
}

// revisionSuccess 比对关闭后的整份进度和新稿，确保不沿用提交人、冻结依据、理由和任务。
func revisionSuccess(t *testing.T, change func(*revisionExample), state, reason string) {
	t.Helper()
	g, out := revisionCheck(t, change, nil)
	// 旧修订保留原号、原经办和审批依据，仅关闭本次任务并推进一次行版本。
	closed := g.progress
	closed.State, closed.Reason, closed.Version = state, reason, closed.Version+1
	closed.Step, closed.Generation, closed.Assignee, closed.IssueCode = 0, 0, flow.Actor{}, ""
	// 新稿版本从一开始，前序必须是本次关闭的行，只有入职仍阻止重复发起。
	draft := flow.Revision{Number: g.progress.Number + 1, State: "DRAFT", Version: 1, Owner: g.owner}
	want := revisionChange{closed: closed, draft: draft, previousID: g.row.ID, keepExclusion: g.row.FormKey == "entry"}
	if out != want {
		t.Fatalf("修订判定 %+v，预期 %+v", out, want)
	}
}

// revisionSuccessCases 同一条审批规则分别核验入职、异动和离职的在办限制。
func revisionSuccessCases(t *testing.T) {
	// 每种表单独立复验，防止非入职业务长期占用。
	for _, form := range []string{"entry", "transfer", "term", "secondment", "exit"} {
		applyForm := func(x *revisionExample) { x.guard.row.FormKey = form }
		t.Run(form+"/return", func(t *testing.T) { revisionSuccess(t, applyForm, "RETURNED", "补交材料") })
		t.Run(form+"/withdraw", func(t *testing.T) {
			revisionSuccess(t, func(x *revisionExample) {
				applyForm(x)
				x.withdraw()
			}, "WITHDRAWN", "")
		})
		// 无人终止审批按退回处理。
		t.Run(form+"/noApprover", func(t *testing.T) {
			revisionSuccess(t, func(x *revisionExample) {
				applyForm(x)
				x.block()
			}, "RETURNED", "重查无人")
		})
	}
}

// revisionRefusal 每项只改变必要条件，并核对稳定业务错误。
type revisionRefusal struct {
	name   string                 // 子项名称。
	change func(*revisionExample) // 从有效样本构造反例。
	want   error                  // 预期的失败原因。
}

// revisionReject 让各拒绝路径共用原件不变和空结果检查。
func revisionReject(t *testing.T, prepare func(*revisionExample), cases []revisionRefusal) {
	// 每个子项都从完整的新样本开始。
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			revisionCheck(t, func(x *revisionExample) {
				// 终止审批的反例统一从受阻状态起步。
				if prepare != nil {
					prepare(x)
				}
				item.change(x)
			}, item.want)
		})
	}
}

// revisionScopeCases 核验当前原单、账套、修订和对应窗口。
func revisionScopeCases(t *testing.T) {
	revisionReject(t, nil, []revisionRefusal{
		{"missingCase", func(x *revisionExample) { x.guard.record = nil }, flow.ErrInvalid},
		{"missingRow", func(x *revisionExample) { x.guard.row = nil }, flow.ErrInvalid},
		{"unstored", func(x *revisionExample) { x.guard.row.ID = 0 }, flow.ErrInvalid},
		{"foreignCase", func(x *revisionExample) { x.guard.record.ID++ }, flow.ErrConflict},
		{"foreignTenant", func(x *revisionExample) { x.guard.record.TenantID++ }, flow.ErrConflict},
		{"wrongRouteBook", func(x *revisionExample) { x.action.Route.BookID++ }, flow.ErrConflict},
		{"foreignBook", func(x *revisionExample) { x.guard.record.BookID++ }, flow.ErrConflict},
		// 同号不同记录、原单已推进、旧页重放分别拒绝。
		{"oldID", func(x *revisionExample) { x.guard.currentID++ }, flow.ErrConflict},
		{"oldRevision", func(x *revisionExample) { x.guard.record.CurrentNo++ }, flow.ErrConflict},
		{"wrongProgress", func(x *revisionExample) { x.guard.progress.Number++ }, flow.ErrConflict},
		{"wrongState", func(x *revisionExample) { x.guard.row.ApprovalState = "VOID" }, flow.ErrConflict},
		{"rowVersion", func(x *revisionExample) { x.guard.row.Version++ }, flow.ErrConflict},
		{"windowNumber", func(x *revisionExample) { x.action.Number++ }, flow.ErrConflict},
		{"windowVersion", func(x *revisionExample) { x.action.ExpectedVersion++ }, flow.ErrConflict},
		{"taskGeneration", func(x *revisionExample) { x.action.Generation++ }, flow.ErrConflict},
	})
}

// revisionBasisCases 不允许缺少送审依据、错误原件或错误提交绑定的单据产生后继。
func revisionBasisCases(t *testing.T) {
	revisionReject(t, nil, []revisionRefusal{
		{"caseOverflow", func(x *revisionExample) { x.guard.record.Version = math.MaxInt64 }, flow.ErrInvalid},
		{"foreignBusiness", func(x *revisionExample) { x.guard.record.BusinessCode = "ORG" }, flow.ErrInvalid},
		{"unknownForm", func(x *revisionExample) { x.guard.row.FormKey = "unknown" }, flow.ErrInvalid},
		{"unknownFormat", func(x *revisionExample) { x.guard.row.FormVersion = "2" }, flow.ErrInvalid},
		{"noSnapshot", func(x *revisionExample) { x.guard.row.Snapshot = nil }, flow.ErrInvalid},
		{"noReceipt", func(x *revisionExample) { x.guard.row.AcceptNo = nil }, flow.ErrInvalid},
		{"notSubmitted", func(x *revisionExample) { x.guard.row.SubmittedAt = nil }, flow.ErrInvalid},
		// 送审后的依据、原经办与提交人不能静默换成接手者。
		{"ruleChanged", func(x *revisionExample) { x.guard.progress.Frozen.RuleID++ }, flow.ErrConflict},
		{"noDigest", func(x *revisionExample) { x.guard.progress.Frozen.Digest = "" }, flow.ErrInvalid},
		{"ownerChanged", func(x *revisionExample) { x.guard.row.OwnerBindingID++ }, flow.ErrConflict},
		{"submitterChanged", func(x *revisionExample) { x.guard.progress.Submitter.BindingID++ }, flow.ErrConflict},
		{"noCurrentOwner", func(x *revisionExample) { x.guard.owner = flow.Actor{} }, flow.ErrForbidden},
		{"firstHasPrevious", func(x *revisionExample) { x.guard.row.PreviousID = &x.guard.record.ID }, flow.ErrInvalid},
	})
}

// revisionActionCases 复核原审批人、提交人绑定及允许的动作。
func revisionActionCases(t *testing.T) {
	revisionReject(t, nil, []revisionRefusal{
		{"notBlocked", func(x *revisionExample) { x.action.Action = "EXCEPTION_RETURN" }, flow.ErrState},
		{"noPermission", func(x *revisionExample) { x.action.Authorized = false }, flow.ErrForbidden},
		{"wrongReviewer", func(x *revisionExample) { x.action.Actor = x.guard.owner }, flow.ErrForbidden},
		{"blankReason", func(x *revisionExample) { x.action.Reason = " " }, flow.ErrInvalid},
		// 撤回按提交时的身份和绑定，不能用接手权或新绑定代替。
		{"rebound", func(x *revisionExample) {
			x.withdraw()
			x.action.Actor.BindingID++
		}, flow.ErrForbidden},
		{"handover", func(x *revisionExample) {
			x.withdraw()
			x.action.Actor = x.guard.owner
		}, flow.ErrForbidden},
		// 不允许由其他审批动作、直接改稿或执行终止走捷径。
		{"approve", func(x *revisionExample) { x.action.Action = "APPROVE" }, flow.ErrState},
		{"revise", func(x *revisionExample) { x.action.Action = "REVISE" }, flow.ErrState},
	})
}

// revisionBlockCases 无人处置必须经完整重查，候选歧义和输入错误不能当作无人。
func revisionBlockCases(t *testing.T) {
	revisionReject(t, (*revisionExample).block, []revisionRefusal{
		{"notExceptional", func(x *revisionExample) { x.action.Exceptional = false }, flow.ErrForbidden},
		{"noReason", func(x *revisionExample) { x.action.Reason = "" }, flow.ErrInvalid},
		{"noRecheck", func(x *revisionExample) { x.action.Route.NodeCode = "" }, flow.ErrInvalid},
		// 原经办、现经办的其他账号同样回避。
		{"oldOwner", func(x *revisionExample) { x.action.Actor.PersonKey = x.guard.progress.Owner.PersonKey }, flow.ErrForbidden},
		{"currentOwner", func(x *revisionExample) { x.action.Actor.PersonKey = x.guard.owner.PersonKey }, flow.ErrForbidden},
		{"candidateRestored", func(x *revisionExample) { x.action.Route.Candidates = revisionSample().action.Route.Candidates }, flow.ErrState},
		{"ambiguous", func(x *revisionExample) {
			c := revisionSample().action.Route.Candidates[0]
			x.action.Route.Candidates = []flow.Candidate{c, c}
		}, flow.ErrAmbiguous},
		{"missingStep", func(x *revisionExample) { x.guard.progress.Step = 0 }, flow.ErrState},
	})
}

// revisionBoundaryCases 号序耗尽或前序断裂必须整体拒绝。
func revisionBoundaryCases(t *testing.T) {
	// 不允许绕回负数、缺失前序或指向自身。
	revisionReject(t, nil, []revisionRefusal{
		{"numberOverflow", func(x *revisionExample) { x.renumber(math.MaxInt32) }, flow.ErrInvalid},
		{"versionOverflow", func(x *revisionExample) {
			x.guard.progress.Version, x.guard.row.Version, x.action.ExpectedVersion = math.MaxInt64, math.MaxInt64, math.MaxInt64
		}, flow.ErrInvalid},
		// 后续修订必须保留有效前序，不能自指。
		{"brokenChain", func(x *revisionExample) {
			x.renumber(2)
			x.guard.row.PreviousID = nil
		}, flow.ErrInvalid},
		{"selfReference", func(x *revisionExample) {
			x.renumber(2)
			x.guard.row.PreviousID = &x.guard.row.ID
		}, flow.ErrInvalid},
	})
}

// revisionStateCases 已取消、已批和已退修订都不能再退，执行封止不等于无人终止审批。
func revisionStateCases(t *testing.T) {
	// 旧页面即使捎带已封止的标记，也不能重开原单。
	for _, state := range []string{"DRAFT", "VOID", "RETURNED", "WITHDRAWN", "APPROVED", "TERMINATED", "APPLIED"} {
		t.Run(state, func(t *testing.T) {
			revisionCheck(t, func(x *revisionExample) {
				x.guard.progress.State, x.guard.row.ApprovalState = state, state
				x.action.Terminated = state == "APPROVED"
			}, flow.ErrState)
		})
	}
	// 受阻时原提交人仍能撤回。
	t.Run("blockedWithdrawal", func(t *testing.T) {
		revisionSuccess(t, func(x *revisionExample) {
			x.block()
			x.withdraw()
		}, "WITHDRAWN", "")
	})
}

// TestPER0014RevisionGuard 只验当前修订结束和生成新稿的纯判定。
func TestPER0014RevisionGuard(t *testing.T) {
	t.Run("success", revisionSuccessCases)
	t.Run("scope", revisionScopeCases)
	t.Run("basis", revisionBasisCases)
	// 分别覆盖普通决定、无人终止、状态互斥与号序边界。
	t.Run("action", revisionActionCases)
	t.Run("blocked", revisionBlockCases)
	t.Run("state", revisionStateCases)
	// 在号码耗尽前仍能发出最后一号。
	t.Run("lastNumber", func(t *testing.T) {
		revisionSuccess(t, func(x *revisionExample) { x.renumber(math.MaxInt32 - 1) }, "RETURNED", "补交材料")
	})
	t.Run("boundary", revisionBoundaryCases)
}
