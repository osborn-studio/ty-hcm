// 结束一次入职审批只退当前修订的未用预留。原单继续拦截重入，重送必须另立修订。
package service

import (
	"math"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// EntryHolds 由编制与工号端按原修订读取，不接受外部输入。
type EntryHolds struct {
	Key    EntryRevision // 仍占用的原修订
	Seat   bool          // 有尚未转实的编制
	Number bool          // 有尚未使用的新号数量
}

// EntryEnd 审批权限和实际身份均由命令端当前复核。
type EntryEnd struct {
	Round      EntryRound  // 预期原版本
	Action     string      // 撤回、退回、无人终止审批
	Authorized bool        // 本次动作的完整授权
	By         EntrySource // 操作人及所用授权来源
	Reason     string      `json:"-"` // 退回或终止原因
	Holds      EntryHolds  // 当前预留情况
}

// EntryRecheck 只按被冻结的规则重新解析，不从页面选人。
type EntryRecheck func(EntryRound) EntryPool

// EntryReturnPlan 在原事务验旧终态后新建修订并切换待办，不能直接将旧单改草稿。
type EntryReturnPlan struct {
	Action     string             // 等待、重派或获准办理的原审批动作
	Previous   int64              // 新稿关联的旧修订号
	NextNumber int32              // 后继业务修订号
	Release    EntryHolds         // 仅当前修订的预留
	KeepOpen   bool               // 保持原单在办排他
	Profile    perstore.EntryPlan // 待核验、审批退回或补交
	round      EntryRound         // 计划绑定的原版本
	owner      ReviewStamp        // 原经办身份
}

// End 原审批尚未处理且快照一致时才判定退占；实际更新必须和新建修订同时提交。
func (s EntrySubmission) End(q EntryEnd, p EntryPool, refresh EntryRecheck) EntryReturnPlan {
	if !s.canEnd(q) {
		return EntryReturnPlan{Action: "DENY"}
	}
	// 只有允许的三项迁移能产生退还计划，拒绝标志不能充当动作。
	switch step := s.endStep(q, p, refresh); step {
	case "RETURN", "WITHDRAW", "EXCEPTION_RETURN":
	default:
		return EntryReturnPlan{Action: step}
	}
	// 退回改好后须重新核验，撤回直接回核验，存在未补交项则先合并。
	profile := s.Profile
	profile.Stage = "RETURNED"
	if q.Action == "WITHDRAW" {
		profile.Stage = "VERIFY"
	}
	k := s.Round
	return EntryReturnPlan{Action: q.Action, Previous: k.Revision, NextNumber: k.Number + 1, Release: q.Holds,
		KeepOpen: true, Profile: profile.Reconcile(), round: k, owner: s.Review.Owner}
}

// canEnd 已批准、旧任务或拿另一份预留重放均拒绝。
func (s EntrySubmission) canEnd(q EntryEnd) bool {
	k := s.Round
	if !s.valid() || !q.Authorized || q.Round != k || q.Holds.Key != k.EntryRevision || !q.By.By.valid() {
		return false
	}
	if k.Number == math.MaxInt32 || k.Version == math.MaxInt64 || k.Task <= 0 || k.Generation <= 0 {
		return false
	}
	// 终态或异常处置后的修订不能再退。
	stage := s.Review.Stage
	return stage == "APPROVING" || stage == "APPROVAL_BLOCKED"
}

// endStep 撤回只认提交身份，审批退回需本次有效任务来源。
func (s EntrySubmission) endStep(q EntryEnd, p EntryPool, refresh EntryRecheck) string {
	if q.Action == "WITHDRAW" && q.By.By == s.Review.Owner {
		return q.Action
	}
	if _, ok := per.ProfileText(q.Reason, 500); !ok {
		return "DENY"
	}
	// 普通退回与无人处置的授权分别校验。
	switch q.Action {
	case "RETURN":
		if s.participant(q.By, p) {
			return q.Action
		}
	case "EXCEPTION_RETURN":
		if s.Review.Stage == "APPROVAL_BLOCKED" && s.independent(q.By.By) {
			return s.noApprover(p, refresh)
		}
	}
	return "DENY"
}

// noApprover 旧池无人或全员缺原件资格时重查。重查仍缺查看权或未查清均不能终止。
func (s EntrySubmission) noApprover(p EntryPool, refresh EntryRecheck) string {
	state := s.candidates(p)
	if refresh == nil || state != "NO_APPROVER" && state != "NO_VIEWER" {
		return "WAIT"
	}
	switch s.candidates(refresh(s.Round)) {
	case "":
		return "REASSIGN"
	case "NO_APPROVER":
		return "EXCEPTION_RETURN"
	default:
		return "WAIT"
	}
}

// NextDraft 仅在取得同修订的实际审批终态后复用原修订迁移。
func (p EntryReturnPlan) NextDraft(old flow.Revision) (flow.Revision, error) {
	if !p.terminal(old) {
		return flow.Revision{}, flow.ErrConflict
	}
	c := flow.Decision{Action: "REVISE", Authorized: true, Actor: old.Owner, Number: old.Number, ExpectedVersion: old.Version, Generation: old.Generation}
	move, err := per.MoveApproval(old, c, false)
	if err != nil {
		return flow.Revision{}, err
	}
	return move.Next, nil
}

// terminal 按原单、原提交人及批准规则核实返回版本，禁止旧决定重用。
func (p EntryReturnPlan) terminal(old flow.Revision) bool {
	k, a := p.round, p.owner
	if !p.KeepOpen || old.Number != k.Number || old.Version != k.Version+1 || old.Generation != 0 || old.Step != 0 {
		return false
	}
	if old.Frozen.RuleID != k.Rule || old.Frozen.Steps != 1 || old.Owner != old.Submitter {
		return false
	}
	// 原经办、提交身份一致的本修订才能从该入口重送。
	if old.Owner.PersonKey != a.Actor || int64(old.Owner.MemberID) != a.Member || old.Owner.BindingID != a.Binding {
		return false
	}
	return p.Action == "WITHDRAW" && old.State == "WITHDRAWN" || (p.Action == "RETURN" || p.Action == "EXCEPTION_RETURN") && old.State == "RETURNED"
}
