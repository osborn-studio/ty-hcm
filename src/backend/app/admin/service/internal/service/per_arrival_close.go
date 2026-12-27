// 原单未到和已报到受阻是两种独立的结束条件，所有结果都交原命令事务执行。
package service

import "go-wind-admin/app/admin/service/internal/per"

// Absence 一名实际有权的到岗确认人核实没来后填写。
type Absence struct {
	Key      ArrivalKey // 当前原批准
	Expected int64      // 预期版本
	Evidence int64      // 本人确实未到的核实依据
	Reason   string     `json:"-"` // 待密封原因
}

// Absent 真未到不必等计划日，不能以此撤销报到、号尽或已有执行结果。
func (v ArrivalCase) Absent(g ArrivalGrant, q Absence) string {
	if q.Key != v.Key || q.Expected != v.Version || q.Evidence <= 0 || !v.CanInspect(g) {
		return "DENY"
	}
	if !per.AbsenceConfirmed(v.Fact.State, q.Reason) {
		return "DENY"
	}
	// 未决争议或任何报到痕迹都须先核实，不能以资料错误报没来。
	if !v.noVisit() || v.NumberExhausted || v.Review.Answer.State != "" || v.Review.ArrivalIssue {
		return "DENY"
	}
	return "CANCEL"
}

// noVisit 必须有明确未到结论，不能把没有读取到资料当作没来。
func (v ArrivalCase) noVisit() bool {
	f := v.Fact
	// 真未到入账后也有编号、版次、来源与登记时刻。
	return f.State == "ABSENT" && f.Actual == "" && f.Episode == "" && v.Inspection == (ArrivalInspection{}) && v.Saved == nil
}

// Correction 已批准的实质错误先转执行受阻；核实无误仍按原单异议规则处理。
func (v ArrivalCase) Correction(g ArrivalGrant, reason string, wrong bool) string {
	if !v.permits(g) || g.Role != "HR" || !g.Actor.Handle || g.Actor.Stamp() != v.Review.Owner {
		return "DENY"
	}
	if _, ok := per.ProfileText(reason, 500); !ok || !v.Approved || v.Change != "NONE" {
		return "DENY"
	}
	// 已成功或结果不明均不能借此另改批准内容。
	if v.Execution != "READY" && v.Execution != "BLOCKED" || !v.Review.ArrivalIssue && v.Review.Answer.State == "" {
		return "DENY"
	}
	if wrong {
		return "BLOCK"
	}
	return "VERIFY"
}

// ClosureBasis 独立处置以执行版本、指令代、当前阻碍证据和处置人身份为一体。
type ClosureBasis struct {
	Key      ArrivalKey  // 原批准和当前指令
	Version  int64       // 执行版本
	Block    int64       // 最新受阻依据
	Digest   string      // 审批及关联事实摘要
	Operator ReviewStamp // 原独立核实人及授权
}

// LockClosure 从锁定与核准更正记录核实，单纯缺额不能充作日期锁。
type LockClosure struct {
	Active        bool // 当前锁仍然有效
	ApprovedByTwo bool // 已核双人核准记录
	Overlaps      bool // 核到本公司账套业务的实际改写日
	Final         bool // 已证实不能解锁办理且没有待核更正
}

// EntryClosure 仅用于本次受阻原入职，不能作为关联改期的终止资格。
type EntryClosure struct {
	Case              ArrivalCase  // 原入职单及实到
	Frozen            ClosureBasis // 已存本次独立核实依据
	Current           ClosureBasis // 关单事务重新查得的版本
	Granted           bool         // 覆盖所有涉及公司、账套、门店的入职处置权
	Participants      []string     // 历次经办、提出、查验和相关委托双方
	AuthorityChecked  bool         // 已核身份及完整参与人清单
	Evidence          int64        // 独立核实凭据
	Reason            string       `json:"-"` // 待密封原因
	Attempts          string       // 已核各次执行和发号结果
	Sealed            bool         // 无在途、旧尝试全部关闭
	Unique            bool         // 已排除重复入职及其他生效途径
	AttendanceChecked bool         // 实到员工、门店、日期、时段和考勤已核
	Handoff           int64        // 已有跟进或交接证据
	Lock              LockClosure  // 锁定事由
	ExhaustionFinal   bool         // 已双核号尽且无可沿用工号
	ApprovedError     bool         // 确需变动原批准
	PermanentLoss     bool         // 核实原查验资格永久失效且无法继续
	SeatHeld          bool         // 仍有未转实编制
	NumberHeld        bool         // 仍有未用新号预留
}

// EntryClosePlan 只有首次核实终止才允许按当前余额释放。
type EntryClosePlan struct {
	Action           string // 查询、回读、废止旧资格、等待、终止
	ReturnSeat       bool   // 退仍保留的编制
	ReturnNumber     bool   // 退未使用的新号预留
	FollowAttendance bool   // 仍需跟进原报到的出勤和未结事项
}

// Decide 先核结果和互斥，再核当前处置资格和各项证据。
func (c EntryClosure) Decide() EntryClosePlan {
	if state := c.outcome(); state != "" {
		return EntryClosePlan{Action: state}
	}
	if !c.independent() {
		return EntryClosePlan{Action: "INVALIDATE"}
	}
	if _, ok := per.ProfileText(c.Reason, 500); !ok || c.Evidence <= 0 || !c.finalCause() {
		return EntryClosePlan{Action: "WAIT"}
	}
	// 未到和实到分别查明，消息、证据冲突和出勤待核不能终止。
	v := c.Case
	arrived := v.verifiedVisit() && c.AttendanceChecked && c.Handoff > 0
	if !arrived && !v.noVisit() || c.Lock.Active && !arrived {
		return EntryClosePlan{Action: "WAIT"}
	}
	return EntryClosePlan{Action: "TERMINATE", ReturnSeat: c.SeatHeld, ReturnNumber: c.NumberHeld, FollowAttendance: arrived}
}

// verifiedVisit 原亲验可以失效，但若有亲验就不能与已核报到事实冲突。
func (v ArrivalCase) verifiedVisit() bool {
	f, p := v.Fact, v.Inspection
	if !f.present(v.Now, v.Zone) {
		return false
	}
	if p == (ArrivalInspection{}) {
		return true
	}
	k := p.Key
	if !k.valid() || k.Scope != v.Key.Scope || k.Case != v.Key.Case || k.Execution != v.Key.Execution || k.Generation > v.Key.Generation {
		return false
	}
	return p.ID > 0 && p.Fact == f.ID && p.Edition == f.Edition && p.Actual == f.Actual && arrivalTime(f.Actual, p.At, v.Now, v.Zone)
}

// outcome 任一结果不明先查，已生效或已封单不得再释放。
func (c EntryClosure) outcome() string {
	v := c.Case
	// 关联改期先回查，再核原入职的各次执行。
	if v.Change == "UNKNOWN" || v.Change == "CHECKING" {
		return "QUERY_CHANGE"
	}
	if v.Execution == "TERMINATED" || v.Execution == "APPLIED" {
		return "REPLAY"
	}
	if v.Execution == "CHECKING" || v.Execution == "UNKNOWN" || c.Attempts == "UNKNOWN" {
		return "QUERY_ENTRY"
	}
	return c.closable()
}

// closable 持有未决改期或未完成封止的受阻单须先等互斥事项办完。
func (c EntryClosure) closable() string {
	if c.Case.Execution != "BLOCKED" || c.Case.Change != "NONE" || !c.Sealed || !c.Unique {
		return "WAIT"
	}
	// 声称没有发出过也必须先由受理记录核清。
	if c.Attempts != "NOT_APPLIED" && c.Attempts != "NEVER_SENT" {
		return "QUERY_ENTRY"
	}
	return ""
}

// independent 原处置依据改变、换绑或失权必须另核，不能让新经办人沿用旧决定。
func (c EntryClosure) independent() bool {
	v, k := c.Case, c.Current
	if !c.Granted || !c.AuthorityChecked || !k.Operator.valid() || len(c.Participants) == 0 || k != c.Frozen {
		return false
	}
	if !v.Key.valid() || k.Key != v.Key || k.Version <= 0 || k.Version != v.Version || k.Block <= 0 || k.Digest == "" {
		return false
	}
	grant := per.ProfileGrant{Actor: k.Operator.Actor, Principal: k.Operator.Principal}
	return grant.Independent(v.Aliases, c.excluded())
}

// excluded 当前查验人和经办也独立纳入，不能只信历史清单。
func (c EntryClosure) excluded() []string {
	v := c.Case
	excluded := append([]string{v.Subject}, c.Participants...)
	for _, s := range []ReviewStamp{v.Review.Owner, v.Inspection.By} {
		if s.Actor != "" {
			excluded = append(excluded, s.Actor)
		}
		if s.Principal != "" {
			excluded = append(excluded, s.Principal)
		}
	}
	return excluded
}

// finalCause 并存阻碍各自核实，不能借别的理由跳过未核锁定或号尽。
func (c EntryClosure) finalCause() bool {
	k := c.Lock
	if k != (LockClosure{}) && (!k.Active || !k.ApprovedByTwo || !k.Overlaps || !k.Final) {
		return false
	}
	if c.Case.NumberExhausted != c.ExhaustionFinal {
		return false
	}
	return k.Active || c.ExhaustionFinal || c.ApprovedError || c.PermanentLoss
}
