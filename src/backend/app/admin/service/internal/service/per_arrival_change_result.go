// 改期与原入职使用两份已有执行结果。这里只判下一步，不派发、不代签或落库。
package service

import (
	"cmp"
	"math"
	"slices"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// DateAmendment 从本次关联修订读取已冻结的原日、原代和实际查验。计划改期没有查验。
type DateAmendment struct {
	Original ArrivalKey        // 改期依据的原指令
	Revision int64             // 关联改期修订
	Day      string            // 申请日期
	Kind     string            // PLAN 或 ACTUAL
	Signed   ArrivalInspection // 本次绑定的唯一亲验
}

// DateInstruction 由当前关联修订锁内读取，不能由回执倒推。
type DateInstruction struct {
	Execution  int64 // 改期执行号，与原执行号不同
	Generation int64 // 改期自身指令代
}

// DateReceipt 经原受理及执行服务核清的单步结果，未批准时没有执行号。
type DateReceipt struct {
	Revision   int64      // 本次改期修订
	Execution  int64      // 回执指向的执行
	Generation int64      // 回执指向的代
	State      string     // 审批退回等终态或已批准执行结果
	Proof      int64      // 已核结果或封止凭据
	Decision   int64      // 独立终止依据
	Written    ArrivalKey // 已写入时对应的新指令
}

// ArrivalProgress 两步结果在同一企业锁内按指令读取。原批准复核包括本次批准链。
type ArrivalProgress struct {
	Current      ArrivalCase       // 当前有效原单及入职执行状态
	Change       DateAmendment     // 关联的改期
	Instruction  DateInstruction   // 改期已存指令
	Receipt      DateReceipt       // 改期结果
	Signer       ArrivalGrant      // 当前重查的原亲验人资格
	HoldsChecked bool              // 已在当前锁内按本次改期核清未退占用
	ExtraHeld    []orgfacts.Period // 本次改期仍占的各段新增日期
	EntryProof   int64             // 原入职的受阻或最终回执
}

// ArrivalRoute 提供处理目标，只有退回或核清终止的改期才计算新增退还范围。
type ArrivalRoute struct {
	Action      string            // 仅回查、继续改期、等待查验或按新代办理
	Execution   int64             // 回查执行号
	Generation  int64             // 回查指令代
	Effective   ArrivalKey        // 当前有效日与原执行
	Invalidate  bool              // 原亲验追加失效记录，保留报到
	ReturnExtra []orgfacts.Period // 原单所占日期绝不在此退还
}

// Decide 先核改期，再核原执行。任一在途时只能按同一指令回查。
func (p ArrivalProgress) Decide() ArrivalRoute {
	v, r := p.Current, p.Receipt
	if !p.related() {
		return ArrivalRoute{Action: "STALE"}
	}
	if p.queryChange() {
		return ArrivalRoute{Action: "QUERY_CHANGE", Execution: r.Execution, Generation: r.Generation}
	}
	if v.Execution == "CHECKING" || v.Execution == "UNKNOWN" {
		return ArrivalRoute{Action: "QUERY_ENTRY", Execution: v.Key.Execution, Generation: v.Key.Generation}
	}
	// 已落实绝不再回到原日；未落实绝不按拟改日执行入职。
	if r.State == "APPLIED" {
		return p.afterWrite()
	}
	return p.beforeWrite()
}

// related 先对齐同根、同修订和当前代，迟到的成功回执也不能倒退原单。
func (p ArrivalProgress) related() bool {
	a, v, r := p.Change, p.Current, p.Receipt
	if !a.valid() || !v.Key.valid() || v.Version <= 0 || r.Revision != a.Revision || !p.matchesInstruction() {
		return false
	}
	// 保持原执行、批准修订和业务范围，只有日期及代次可变。
	next := a.Original
	next.Day, next.Generation = a.Day, next.Generation+1
	if p.queryChange() {
		return (v.Key == a.Original || v.Key == next) && (r.Written == (ArrivalKey{}) || r.Written == next)
	}
	if r.State != "APPLIED" {
		return v.Key == a.Original && r.Written == (ArrivalKey{})
	}
	return r.Proof > 0 && r.Written == next && v.Key == next
}

// queryChange 即使已看到符合预期的新日，回执未核清也不能推定改期成功。
func (p ArrivalProgress) queryChange() bool {
	v, r := p.Current, p.Receipt
	return r.State == "UNKNOWN" || r.State == "CHECKING" || v.Change == "UNKNOWN" || v.Change == "CHECKING"
}

// matchesInstruction 退回、撤回和终止审批须在改期执行创建以前，已批后逐项核号。
func (p ArrivalProgress) matchesInstruction() bool {
	r, i := p.Receipt, p.Instruction
	if r.Execution != i.Execution || r.Generation != i.Generation {
		return false
	}
	switch r.State {
	case "RETURNED", "WITHDRAWN", "APPROVAL_TERMINATED":
		return i == (DateInstruction{}) && p.Current.Change == "NONE"
	default:
		return p.Current.Change != "APPROVING" && i.Execution > 0 && i.Execution != p.Change.Original.Execution && i.Generation > 0
	}
}

// valid 计划不带亲验，实到必须与批准绑定的查验相符。
func (a DateAmendment) valid() bool {
	k := a.Original
	_, err := per.BusinessPeriod(a.Day, "")
	if !k.valid() || k.Generation == math.MaxInt64 || a.Revision <= 0 || a.Revision == k.Revision || err != nil || k.Day == a.Day {
		return false
	}
	if a.Kind == "PLAN" {
		return a.Signed == (ArrivalInspection{})
	}
	s := a.Signed
	return a.Kind == "ACTUAL" && s.ID > 0 && s.Key == k && s.Actual == a.Day && s.By.valid() && s.Fact > 0 && s.Edition > 0
}

// beforeWrite 只推进改期自身，原执行受阻仍须另行核实。
func (p ArrivalProgress) beforeWrite() ArrivalRoute {
	r, v := p.Receipt, p.Current
	if v.Execution != "READY" && v.Execution != "BLOCKED" {
		return ArrivalRoute{Action: "WAIT"}
	}
	switch r.State {
	case "RETURNED", "WITHDRAWN", "APPROVAL_TERMINATED", "TERMINATED":
		return p.reverted()
	case "BLOCKED":
		if r.Proof > 0 {
			return ArrivalRoute{Action: "BLOCKED_CHANGE", Effective: v.Key}
		}
	case "READY":
		// 已批未落实也要核原查验，不能等写入新日以后才发现换绑。
		if v.Approved && v.Change == "APPROVED" && v.Execution == "READY" && p.readyToChange() {
			return ArrivalRoute{Action: v.numberStep("APPLY_CHANGE"), Effective: v.Key}
		}
	}
	return ArrivalRoute{Action: "WAIT"}
}

// reverted 仅在审批已结束或改期执行已获独立核准终止时，交原命令退一次新增预留。
func (p ArrivalProgress) reverted() ArrivalRoute {
	r, a := p.Receipt, p.Change
	if r.Proof <= 0 || (r.State == "TERMINATED" || r.State == "APPROVAL_TERMINATED") && r.Decision <= 0 {
		return ArrivalRoute{Action: "WAIT"}
	}
	out := p.releaseWindow()
	if out.Action != "" {
		return out
	}
	// 余量查清后才决定是否重新查验。
	out.Action, out.Invalidate = "REINSPECT", a.Kind == "ACTUAL"
	if p.Current.noVisit() {
		out.Action = "PENDING_ARRIVAL"
	}
	if p.Current.Execution == "BLOCKED" {
		out.Action = "BLOCKED_ENTRY"
	}
	return out
}

// releaseWindow 核清并校验每一段剩余占用，不允许推算整段，也不修改原快照。
func (p ArrivalProgress) releaseWindow() ArrivalRoute {
	if !p.HoldsChecked {
		return ArrivalRoute{Action: "QUERY_HOLDS", Effective: p.Change.Original}
	}
	rows := slices.Clone(p.ExtraHeld)
	slices.SortFunc(rows, func(a, b orgfacts.Period) int { return cmp.Compare(a.From, b.From) })
	// 相邻允许，在上一段结束前又起一段或超过原计划首日均拒绝。
	start := p.Change.Day
	for _, row := range rows {
		if _, err := per.InclusiveLast(row); err != nil || row.From < start || row.Until > p.Change.Original.Day {
			return ArrivalRoute{Action: "STALE"}
		}
		start = row.Until
	}
	return ArrivalRoute{Effective: p.Change.Original, ReturnExtra: rows}
}

// afterWrite 原入职失败也按当前新日处置，整单独立终止资格交 0043 判定。
func (p ArrivalProgress) afterWrite() ArrivalRoute {
	v := p.Current
	out := ArrivalRoute{Action: "WAIT", Effective: v.Key}
	if v.Execution == "READY" && v.Change == "NONE" && v.Approved {
		out.Action = p.entryStep()
		return out
	}
	// 成功、封单或受阻都要有该次入职执行本身的证据。
	if p.EntryProof <= 0 {
		return out
	}
	switch v.Execution {
	case "BLOCKED":
		out.Action = "BLOCKED_ENTRY"
	case "APPLIED", "TERMINATED":
		out.Action = "REPLAY"
	}
	return out
}

// entryStep 仅实际查验与新日一致的改期自动继续；计划批准始终回到待查验。
func (p ArrivalProgress) entryStep() string {
	v := p.Current
	if !p.activeStep() {
		return "WAIT"
	}
	if p.Change.Kind == "PLAN" {
		if v.noVisit() {
			return "PENDING_ARRIVAL"
		}
		return "REINSPECT"
	}
	// 新日已落实时，用原亲验继续，不能补签一份确认。
	if p.readyToChange() {
		return v.numberStep("AUTO_ENTRY")
	}
	return "WAIT"
}

// activeStep 已终结或另有直接确认时不能再走改期办理。
func (p ArrivalProgress) activeStep() bool {
	switch p.Current.Review.Stage {
	case "PROCESSING", "PENDING_ARRIVAL", "BLOCKED", "DATE_APPROVED":
		return p.Current.Saved == nil
	default:
		return false
	}
}

// readyToChange 签署人、绑定、代理、核准日和报到事实须与改期时保存的原查验完全一致。
func (p ArrivalProgress) readyToChange() bool {
	v, g := p.Current, p.Signer
	if !p.activeStep() || !v.Review.DuplicateClear || v.Review.ArrivalIssue || v.Review.Answer.State != "" {
		return false
	}
	if p.Change.Kind == "PLAN" {
		return true
	}
	s := p.Change.Signed
	if !v.permits(g) || !g.Actor.Arrival || s.By != g.Actor.Stamp() || v.Inspection != s {
		return false
	}
	return s.Person && s.Original && s.Match && s.Current && v.verifiedVisit() && v.Review.arrivalAccepted()
}
