// 入职原申请在命令事务内按本修订重核。审批、在办排他和预留分别由现有负责方落库。
package service

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// EntryRevision 原单在办排他按根维持，预留和审批只认此次修订。
type EntryRevision struct {
	Scope    ArrivalScope // 入职范围
	Case     int64        // 根单
	Revision int64        // 修订主键
}

// EntryRound 审批步骤只允许入职原申请的一步，版本与任务代均参与核对。
type EntryRound struct {
	EntryRevision       // 本次修订
	Number        int32 // 业务修订号
	Version       int64 // 当前修订版本
	Rule          int64 // 冻结规则
	Task          int64 // 审批任务，未送审时为空
	Generation    int32 // 任务代次
}

// EntrySource 只接收审批端按同一来源核权后仍有效的候选。
type EntrySource struct {
	Pool int64       // 任务池行，未提交时尚未建立
	By   ReviewStamp // 当前获权的双方
	Set  string      // 本来源可核看的完整必看件集合摘要，无权时为空
}

// EntryPool 来源为本次锁内的规则解析或原任务重查，查询失败不能当作无人。
type EntryPool struct {
	Round   EntryRound    // 原规则及修订
	Checked bool          // 已核清完整范围
	Sources []EntrySource // 每条均具备该步审批资格
}

// EntryQuota 仅查本版的冲突、编制和工号，免占编制仍查号。真实预留交原命令。
type EntryQuota func(EntryRevision) bool

// EntrySubmission 在当前企业锁内由原单、核验、共用资料和查重事实重建。
type EntrySubmission struct {
	Round        EntryRound            // 送审依据
	Review       EntryVerification     // 逐项核验与确认
	Profile      perstore.EntryProfile // 在职范围变化
	Names        perstore.CandidateSet // 实时完整同名集合
	Checks       []perstore.NameCheck  // 同代核对结论
	Arrangements bool                  // 本版用工安排和相关依据已核准
}

// SubmissionPlan 只给出本版本送审所需的动作，不创建任务或占用。
type SubmissionPlan struct {
	Action       string        // 送审或当前缺项
	Reserve      EntryRevision // 成功时才允许在原事务为本版预留
	Confirmation string        // 代录是否获本人确认
}

// Submit 审批人有完整原件权限才可受理，此时还不需要核看凭据。
func (s EntrySubmission) Submit(a ReviewActor, p EntryPool, available EntryQuota) SubmissionPlan {
	k := s.Round
	if !s.valid() || !a.Handle || a.Stamp() != s.Review.Owner || k.Task != 0 || k.Generation != 0 {
		return SubmissionPlan{Action: "DENY"}
	}
	// 未解决的资料或重复员工问题优先回原单处理。
	if s.Review.Stage != "VERIFY" || !s.rechecked() || !s.Review.Ready() {
		return SubmissionPlan{Action: "VERIFY"}
	}
	if step := s.candidates(p); step != "" {
		return SubmissionPlan{Action: step}
	}
	// 仅携带本次锁内读取的修订号，不从页面取得实际占用。
	if available == nil || !available(k.EntryRevision) {
		return SubmissionPlan{Action: "WAIT_QUOTA"}
	}
	return SubmissionPlan{Action: "SUBMIT", Reserve: k.EntryRevision, Confirmation: s.Review.ConfirmationLabel()}
}

// valid 原单、资料与查重必须属于同一范围，历次参与方包括当前经办。
func (s EntrySubmission) valid() bool {
	k, n, r := s.Round, s.Names, s.Review
	base := ArrivalKey{Scope: k.Scope, Case: k.Case, Revision: k.Revision, Day: r.Start}
	if !base.original() || k.Number <= 0 || k.Version <= 0 || k.Rule <= 0 || !r.Owner.valid() || r.Version <= 0 {
		return false
	}
	// 委托方也须纳入历史回避。
	if n.Tenant != k.Scope.Tenant || n.Book != k.Scope.Book || n.Revision != k.Revision || n.Binding != r.Owner.Binding {
		return false
	}
	return n.Subject != "" && slices.Contains(n.Handlers, r.Owner.Actor) && (r.Owner.Principal == "" || slices.Contains(n.Handlers, r.Owner.Principal))
}

// rechecked 已核准资料、代录确认状态、同名核验和在职范围在送审及同意时均重算。
func (s EntrySubmission) rechecked() bool {
	r, profile := s.Review, s.Profile
	if !s.Arrangements || r.ArrivalIssue || r.Mode != "SELF" && r.Mode != "PROXY" || s.nameStep("VERIFY") != "VERIFY" {
		return false
	}
	profile.Stage = r.Stage
	plan := profile.Reconcile()
	return !profile.Recovery && !profile.Disputed && !profile.CardPending && !plan.Reconfirm && plan.Stage == r.Stage
}

// nameStep 无同名或唯一已核同人按原身份办理，弱匹配必须整组核对。
func (s EntrySubmission) nameStep(step string) string {
	switch s.Names.Project().State {
	case "NONE", "UNIQUE":
		return step
	case "CANDIDATES":
		return s.Names.Resume(s.Checks, step)
	default:
		return "REVIEW"
	}
}

// independent 复用共用资料的别名、委托双方与历次经办回避规则。
func (s EntrySubmission) independent(a ReviewStamp) bool {
	g := per.ProfileGrant{Actor: a.Actor, Principal: a.Principal}
	n := s.Names
	return a.valid() && g.Independent(n.Aliases, append([]string{n.Subject}, n.Handlers...))
}

// candidates 区分无人、有人但均无原件资格、以及查询失败。
func (s EntrySubmission) candidates(p EntryPool) string {
	if !p.Checked || p.Round != s.Round {
		return "WAIT"
	}
	step := "NO_APPROVER"
	for _, row := range p.Sources {
		if !s.independent(row.By) {
			continue
		}
		// 同一人持有多个来源时，也必须有一条能核全套。
		step = "NO_VIEWER"
		if row.canView() {
			return ""
		}
	}
	return step
}

// canView 只认当前完整集合。
func (r EntrySource) canView() bool {
	key, ok := per.ProfileText(r.Set, 64)
	return ok && key == r.Set
}
