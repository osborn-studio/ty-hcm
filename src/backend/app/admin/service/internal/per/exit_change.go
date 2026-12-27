// 未确认离职的关联改动独立送审。新结果实际生效前不替换有效截止。
package per

import (
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// ExitArrangement 指向当前有效离职安排，改期不改变原提交人的责任。
type ExitArrangement struct {
	ExitSchedule          // 已批准的具体工作与截止。
	RevisionID      int64 // 有效安排的修订，替代或已确认后恢复会另立。
	CutoffEpoch     int64 // 截止代次，防止改回同日时误用旧稿。
	SubmitBindingID int64 // 这份安排的实际提交绑定。
}

// ExitInterlock 来自同一雇佣及原单锁内的其他在途事项，未提交的草稿不占位。
type ExitInterlock struct {
	Change       bool // 已提交改期或取消，含已批准未落地。
	Replacement  bool // 替代在办。
	Confirmation bool // 已在确认原离职。
	Restore      bool // 正恢复原执行。
	Correction   bool // 已有离职更正。
	Unknown      bool // 任一相关结果未查明。
}

// ExitChangeRequest 依据持锁重读的办理身份、执行进度和原单日期决定能否提出。
type ExitChangeRequest struct {
	Source         ExitArrangement // 草稿所据的原安排。
	Action         string          // 改期或取消。
	NewDay         string          // 仅改期提供。
	Reason         string          // 本次改动理由。
	BindingID      int64           // 本次提出人的有效绑定。
	Authorized     bool            // 已核准本公司及门店离职办理权。
	OriginalState  string          // 当前原单执行状态，区别于审批状态。
	Unapplied      bool            // 已证实原单未生效。
	AttemptsClosed bool            // 全部旧尝试已封止或证实没有发起。
	Dates          ExitDateBasis   // 适用于新日期的最新变动和锁期。
}

// ExitChange 仅表示一份可另行送审的不可变改动，保留两次提交的独立身份。
type ExitChange struct {
	original        ExitArrangement // 送审时锁定的原安排。
	submitBindingID int64           // 本次申请人，后续只用其本人资格办理本次改动。
	newDay          string          // 空表示已验证的取消请求。
}

// Pending 核对在用修订身份，真实时区和日期由截止判定复核。
func (s ExitArrangement) Pending() bool {
	return s.State == "PENDING" && s.RevisionID > 0 && s.CutoffEpoch > 0 && s.SubmitBindingID > 0
}

// Submit 只接受当前未确认安排，已超过当地截止不得从草稿新提。
func (q ExitChangeRequest) Submit(current ExitArrangement, at time.Time, busy ExitInterlock) (ExitChange, error) {
	if !q.Authorized || q.BindingID <= 0 || strings.TrimSpace(q.Reason) == "" {
		return ExitChange{}, orgfacts.ErrInvalid
	}
	// 原提交人受阻不等于禁止其他获权 HR 依法另审。
	if !current.Pending() || current != q.Source || busy != (ExitInterlock{}) || !q.canPropose() {
		return ExitChange{}, orgfacts.ErrConflict
	}
	status, err := current.At(at)
	if err != nil || status.OffRoster {
		return ExitChange{}, orgfacts.ErrConflict
	}
	// 申请日以原工作所在地为准，不能从请求读取。
	if err = q.checkDay(at.In(status.Cutoff.Location()).Format(time.DateOnly)); err != nil {
		return ExitChange{}, err
	}
	return ExitChange{original: current, submitBindingID: q.BindingID, newDay: q.NewDay}, nil
}

// canPropose 结果待核只能回查，受阻须核清未办且没有悬而未决的指令。
func (q ExitChangeRequest) canPropose() bool {
	return q.OriginalState == "READY" || q.OriginalState == "BLOCKED" && q.Unapplied && q.AttemptsClosed
}

// checkDay 取消不携带改期日期，改期可以提前到提交当天。
func (q ExitChangeRequest) checkDay(today string) error {
	switch q.Action {
	case "CANCEL_EXIT":
		if q.NewDay != "" {
			return orgfacts.ErrInvalid
		}
	case "RESCHEDULE":
		// 不能早于提交日，也不能借改期绕开锁定或已有的生效变动。
		if q.NewDay == "" || q.NewDay < today {
			return orgfacts.ErrConflict
		}
	default:
		return orgfacts.ErrInvalid
	}
	return q.Dates.CheckChange(q.Source.LastDay, q.NewDay)
}

// ExitProgress 锁内读取本次申请的进度，成功回查的时间以原实际生效时刻为准。
type ExitProgress struct {
	Current          ExitArrangement // 本次申请关联的当前有效原单。
	At               time.Time       // 核查时刻，成功回执用已核实的原办理时刻。
	Approval         string          // 本次改动的审批状态。
	Execution        string          // 仅已批准的改动有执行状态。
	IncludesRecovery bool            // 本次原批准已包含恢复核查，跨日不得跳过原审批人复权。
}

// ExitChangeDecision 原截止和本次办理结果分开，恢复在职不意味着恢复旧权限。
type ExitChangeDecision struct {
	LastDay        string        // 应采用的最后工作日，取消生效后为空。
	Interlock      ExitInterlock // 未办结前阻断其他改动、替代、确认和恢复。
	OriginalPassed bool          // 原截止已经过去，原停权事实不能被跨日办理抹去。
	NeedsRecovery  bool          // 需要重新核验恢复资格、现卡、范围和编制。
	HistoryOnly    bool          // 新截止也已过，只补历史且仍待确认。
	SealOriginal   bool          // 仅取消生效才与关闭原离职同时办理。
}

// ExitRecheck 提出人资格和跨日恢复依据都须由本次办理方重新核准。
type ExitRecheck struct {
	Dates            ExitDateBasis // 办理时锁内重读的原雇佣期间、所有生效变动及适用锁期。
	BindingID        int64         // 本次改动提交人的当前绑定。
	Authorized       bool          // 该人仍具有此工作离职办理权。
	RecoveryVerified bool          // 原批准已覆盖恢复且所需依据至实际办理时仍有效。
}

// CanApply 只判断本次是否可办理，已成功或未知的执行不能重投。
func (c ExitChange) CanApply(p ExitProgress, check ExitRecheck) bool {
	if !check.Authorized || check.BindingID != c.submitBindingID || p.Approval != "APPROVED" || p.Execution != "READY" {
		return false
	}
	// 以此刻重算跨日情况，不沿用批准当日的结论。
	d, err := c.Progress(p)
	// 即使新截止已过，只要本次批准包含恢复，仍须复查原审批人和办理依据。
	return err == nil && (check.RecoveryVerified || !d.NeedsRecovery && !p.IncludesRecovery) &&
		check.Dates.CheckChange(c.original.LastDay, c.newDay) == nil
}

// Progress 关联申请不改原提交人，也不靠批准本身推定改期或取消已生效。
func (c ExitChange) Progress(p ExitProgress) (ExitChangeDecision, error) {
	if c.submitBindingID <= 0 || c.original != p.Current || !p.Current.Pending() {
		return ExitChangeDecision{}, orgfacts.ErrConflict
	}
	s, err := p.Current.At(p.At)
	if err != nil {
		return ExitChangeDecision{}, err
	}
	// 任何合法结束但未生效的情形都继续按原截止判断。
	d := ExitChangeDecision{LastDay: p.Current.LastDay, OriginalPassed: s.OffRoster}
	if err = d.resolve(p); err != nil {
		return ExitChangeDecision{}, err
	}
	if p.Execution == "APPLIED" || d.Interlock.Change {
		day := p.At.In(s.Cutoff.Location()).Format(time.DateOnly)
		d.applyDates(c.newDay, day, p.Execution == "APPLIED")
	}
	return d, nil
}

// resolve 在途审批与在途执行分开，失效或不认识的组合不能解开互斥。
func (d *ExitChangeDecision) resolve(p ExitProgress) error {
	if p.Approval != "APPROVED" && p.Execution != "" {
		return orgfacts.ErrConflict
	}
	// 审批退回、撤回或无人依法结束均无执行。
	switch p.Approval {
	case "PENDING", "BLOCKED":
		d.Interlock.Change = true
	case "RETURNED", "WITHDRAWN":
		return nil
	case "APPROVED":
		return d.execution(p.Execution)
	default:
		return orgfacts.ErrInvalid
	}
	return nil
}

// execution 结果未明仅回查，受阻不会释放在途互斥。
func (d *ExitChangeDecision) execution(state string) error {
	switch state {
	case "READY", "BLOCKED", "CHECKING":
		d.Interlock = ExitInterlock{Change: true, Unknown: state == "CHECKING"}
	case "TERMINATED", "APPLIED":
		return nil
	default:
		return orgfacts.ErrInvalid
	}
	return nil
}

// applyDates 跨日先看旧截止，再按实际办理地日期区分仅补历史或恢复在职。
func (d *ExitChangeDecision) applyDates(last, today string, applied bool) {
	d.NeedsRecovery = d.OriginalPassed && (last == "" || last >= today)
	if !applied {
		return
	}
	// 仍有最后工作日就保留待确认安排，不能套用已确认后更正的规则。
	d.LastDay, d.SealOriginal = last, last == ""
	// 提前改动也可能等到新日之后才生效，此时原截止尚未过去。
	d.HistoryOnly = last != "" && last < today
}

// CheckChange 新最后日要能单独作为离职日，另核对在册与任职状态实际改变的所有日期。
func (b ExitDateBasis) CheckChange(last, next string) error {
	before, err := BusinessPeriod(last, last)
	work := orgfacts.Period{From: b.First, Until: b.Until}
	if err != nil || !validWindow(work) || !exitDayIn(work, last) {
		return orgfacts.ErrInvalid
	}
	// 取消恢复原雇佣，未定自然止日时检查开放期间。
	if next == "" {
		if _, err = b.latestChange(); err != nil {
			return err
		}
		return b.checkLocks(orgfacts.Period{From: before.Until, Until: b.Until})
	}
	return b.revisedLocks(work, before.Until, next)
}

// revisedLocks 改期先按新最后日核最近生效变动，再核两个截止之间的半开区间。
func (b ExitDateBasis) revisedLocks(work orgfacts.Period, before, next string) error {
	after, err := BusinessPeriod(next, next)
	if err != nil {
		return err
	}
	first, err := b.latestChange()
	if err != nil {
		return err
	}
	if next < first || !exitDayIn(work, next) {
		return orgfacts.ErrConflict
	}
	// 原截止以后的未变区间不重写。提前含新末日，延后从原截止起补到新末日。
	return b.checkLocks(orgfacts.Period{From: min(before, next), Until: max(before, after.Until)})
}

// checkLocks 新旧末日相同不改写在册日期，仍须拒绝损坏的锁期依据。
func (b ExitDateBasis) checkLocks(span orgfacts.Period) error {
	for _, lock := range b.Locked {
		// 无法验证的锁期不能当作未锁定。
		if !validWindow(lock) {
			return orgfacts.ErrInvalid
		}
		// 相接的锁期没有覆盖改写日。
		if span.From != span.Until && intersectsWindow(span, lock) {
			return orgfacts.ErrConflict
		}
	}
	return nil
}
