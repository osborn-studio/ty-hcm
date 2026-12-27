// 仅复核因真实号尽导致执行受阻的原单。签署、封止与释放在外层同一事务办理。
package perstore

import (
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// NumberDisposer 由本次核权、别名归并及原单历次经办记录还原。
type NumberDisposer struct {
	Root       string   // 实际处置自然人
	Authorized bool     // 当前绑定有效且具本类独立处置权，覆盖双方全部范围
	Maker      string   // 原经办人根
	Proposer   string   // 本次异常处置提出人根
	History    []string // 已核清的其余经办、提出及须回避的自然人
}

// NumberAttendance 实际报到与未到的核实结果。保留交接，不改变结算结论。
type NumberAttendance struct {
	State    string    // 实际来过或确实未到
	At       time.Time // 原始报到时刻
	Evidence string    // 报到、查验或未到的核实依据
	Checkers []string  // 历次查验人根
	Handoff  string    // 已到者实际出勤核实和待办交接
}

// NumberBlock 仅从已获批的有效执行指令、回查和本代处置证据构造。
type NumberBlock struct {
	Review       StaffSeriesReview // 已双核的本次最大号
	SeriesState  string            // 末号发出后的重核尚不能算已尽
	Lookup       StaffLookup       // 复核本人确须新号
	Kind         string            // 入职或调入
	Stage        string            // 原单执行状态
	Current      bool              // 执行版本、指令代、阻碍依据、批准和无其他待决关闭均已复查
	NumberResult string            // 发号回执
	WorkResult   string            // 入职或调动双方完整办理结果
	Sealed       bool              // 旧尝试已封且无其他生效途径
	DateChange   string            // 改期两步已结清或无改期
	Disposer     NumberDisposer    // 当前独立处置人
	Attendance   NumberAttendance  // 实到核实
	ReasonRef    string            // 未办成原因依据
}

// NumberClosure 只允许原单整体处置，不提供未入职或撤销原工作的动作。
type NumberClosure struct {
	Attendance NumberAttendance // 原始报到和出勤交接
	ContactHR  bool             // 已到须通知经办人跟进，并提示员工联系 HR
	KeepSource bool             // 调入受阻保留原工作和占用
	ReasonRef  string           // 原因依据
}

// ReviewClosure 不在此写执行状态，调用方重验签署后才可封止。
func (b NumberBlock) ReviewClosure() (NumberClosure, error) {
	if err := b.exhausted(); err != nil {
		return NumberClosure{}, err
	}
	if !b.unapplied() {
		return NumberClosure{}, orgfacts.ErrConflict
	}
	// 核处置人和历次实际经办、查验人，不能用代理绕过。
	if !b.Disposer.independent(b.Lookup.Root, b.Attendance.Checkers) {
		return NumberClosure{}, orgfacts.ErrForbidden
	}
	if !b.Attendance.validFor(b.Kind) || !staffKey(b.ReasonRef) {
		return NumberClosure{}, orgfacts.ErrMissing
	}
	b.Attendance.Checkers = slices.Clone(b.Attendance.Checkers)
	return NumberClosure{Attendance: b.Attendance, ContactHR: b.Attendance.State == "ARRIVED",
		KeepSource: b.Kind == "TRANSFER", ReasonRef: b.ReasonRef}, nil
}

// exhausted 不能拿他司上限、暂时排不到号或可以沿用旧号的申请终止。
func (b NumberBlock) exhausted() error {
	r := b.Review
	if _, err := r.Check(nil); err != nil {
		return err
	}
	if r.Rule.TenantID != b.Lookup.TenantID || r.Company != b.Lookup.Company || r.VerifiedMax != StaffLimit || b.SeriesState != "EXHAUSTED" {
		return ErrSeriesChanged
	}
	// 先重新对本人原号归属。
	no, err := b.Lookup.Resolve()
	if err != nil {
		return err
	}
	if no != "" {
		return ErrSeriesChanged
	}
	return nil
}

// unapplied 所有相关回执均明确未办成，未知或已经成功只允许回查。
func (b NumberBlock) unapplied() bool {
	return b.Stage == "BLOCKED" && b.Current && b.Sealed && b.NumberResult == "NOT_APPLIED" &&
		b.WorkResult == "NOT_APPLIED" && (b.DateChange == "NONE" || b.DateChange == "CLOSED")
}

// independent 历次参与人按自然人根回避，失权或资料不全不能放行。
func (d NumberDisposer) independent(employee string, checkers []string) bool {
	if !d.Authorized || !independentReview(d.Root, employee) || !independentReview(d.Root, d.Maker) || !independentReview(d.Root, d.Proposer) {
		return false
	}
	// 同一自然人的旧绑定也不能漏核。
	for _, root := range slices.Concat(d.History, checkers) {
		if !independentReview(d.Root, root) {
			return false
		}
	}
	return true
}

// validFor 调入不造入职报到，已来一律要求保留交接。
func (a NumberAttendance) validFor(kind string) bool {
	if kind == "TRANSFER" {
		return a.State == "" && a.At.IsZero() && a.Evidence == "" && a.Handoff == "" && len(a.Checkers) == 0
	}
	if kind != "ENTRY" || !staffKey(a.Evidence) {
		return false
	}
	// 不能把有报到或交接痕迹的单据当作未到。
	if a.State == "ABSENT" {
		return a.At.IsZero() && a.Handoff == "" && len(a.Checkers) == 0
	}
	return a.State == "ARRIVED" && !a.At.IsZero() && staffKey(a.Handoff)
}
