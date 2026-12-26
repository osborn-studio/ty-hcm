// 异动只判定持锁时允许的动作，不在这里写审批、执行、岗位或预留。
package per

import (
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// MoveVersion 每次签署绑定本次前态、冻结批准、执行版和指令代。
type MoveVersion struct {
	BlockID    int64  // 本次受阻证据，仅受阻时使用
	Tenant     int64  // 企业
	Revision   int64  // 批准修订
	Execution  int64  // 原执行
	Version    int64  // 执行版本
	Generation int64  // 指令代次
	State      string // 执行前态
	Approval   string // 原批准摘要
}

// MoveWindow 两边需要实际改写的半开日期区间。
type MoveWindow struct {
	Area   ActionArea      // 账套、公司和门店
	Period orgfacts.Period // 实际涉及的日期
}

// MoveCase 只读原有效修订及该单全部办理范围。
type MoveCase struct {
	Block       MoveBlock     // 本次签署依赖的已入账阻碍
	NaturalLast string        // 原兼岗或支援自然末日，开放兼岗为空
	Current     MoveVersion   // 当前执行依据
	Person      string        // 员工根
	Kind        string        // 原异动类别
	Company     string        // 原公司
	Target      string        // 调入公司
	Due         string        // 原定生效日或选定末日
	Changes     []MoveWindow  // 受影响的全部期间
	Excluded    []string      // 历次经办、提出及须回避的失权主体
	Pending     *MoveProposal // 未完成的取消请求
}

// MoveFacts 来自同一锁内的指令查证，不能接受客户端自证。
type MoveFacts struct {
	Locks    []MoveLock // 完整适用锁期及待核更正
	At       time.Time  // 数据库时刻
	Zone     string     // 公司核准时区
	Result   string     // 原尝试或并发关闭的查证结果
	Sealed   bool       // 原尝试全部关闭或已证实从未发起
	Eligible bool       // 原批准及执行资格均具备
	Verified bool       // 已核清没有重复或其他在途结果
}

// MoveProposal 只存取消提出时的身份和授权凭据，不保存可沿用的权限。
type MoveProposal struct {
	Version   MoveVersion // 提出时的原修订
	ID        int64       // 取消核对记录
	Root      string      // 实际提出人根
	Principal string      // 提出时的委托人根
	Basis     string      // 绑定及授权版本
	Reason    string      // 受控原因引用
}

// MoveAction 取消复核必须重验提出人和确认人。
type MoveAction struct {
	Signed   string          // 已签处置身份、委托及授权依据
	Evidence string          // 独立核查证据
	Action   string          // 办理动作
	Actor    ActionAuthority // 实际操作者现行授权
	Proposer ActionAuthority // 当前重验的提出人
	Expected MoveVersion     // 签署版本
	Decision int64           // 处置记录号
	Reason   string          // 原因引用
}

// MoveDecision 交给 0017 及原单事务按前置版本落账，不能直接代替成功回执。
type MoveDecision struct {
	VoidTermination int64         // 本次须作废的处置记录，不写终止命令号
	Block           MoveBlock     // 本次受阻证据的实际交集
	Invalidate      int64         // 同事务关闭的未完成取消号
	Action          string        // 本次唯一可办动作
	State           string        // 允许登记的执行状态
	Pending         *MoveProposal // 提出后等待复核
	ReleaseRevision int64         // 仅关闭时退这一修订新增而未转实的预留并解除双方在办
}

// Decide 已办结果只有回读路径。
func (m MoveCase) Decide(f MoveFacts, a MoveAction) (MoveDecision, error) {
	if !m.valid() {
		return MoveDecision{}, orgfacts.ErrInvalid
	}
	// 并发办理结果可能先于本地执行状态更新，查实后只回读该终态。
	if f.Verified && isMoveTerminal(f.Result) {
		return MoveDecision{Action: "READ", State: f.Result}, nil
	}
	if isMoveTerminal(m.Current.State) {
		return MoveDecision{Action: "READ", State: m.Current.State}, nil
	}
	// 查证永远先于抢取消、确认或处置权。
	if m.Current.State == "CHECKING" || !f.Verified || !f.Sealed || f.Result != "NOT_APPLIED" {
		return MoveDecision{Action: "QUERY", State: m.Current.State}, nil
	}
	if m.Current != a.Expected {
		return MoveDecision{}, orgfacts.ErrConflict
	}
	return m.transition(f, a)
}

// isMoveTerminal 已生效、已取消或已独立终止的异动不再产生释放动作。
func isMoveTerminal(state string) bool {
	return state == "APPLIED" || state == "TERMINATED"
}

// valid 只认异动，不给入职、离职或审批受阻套用取消。
func (m MoveCase) valid() bool {
	k := m.Current
	if k.Tenant < 1 || k.Revision < 1 || k.Execution < 1 || k.Version < 1 || k.Generation < 1 || k.Approval == "" {
		return false
	}
	_, err := parseDay(m.Due)
	return err == nil && independentPerson(m.Person) && ((Matter{Kind: m.Kind}).move() || m.Kind == "PAY_GROUP") && m.scoped()
}

// scoped 调入任一侧缺失均不允许只关闭另一侧。
func (m MoveCase) scoped() bool {
	companies := map[string]bool{}
	for _, c := range m.Changes {
		if !validWindow(c.Period) {
			return false
		}
		companies[c.Area.Company] = true
	}
	if m.Kind == "TRANSFER" {
		return len(companies) == 2 && companies[m.Company] && companies[m.Target] && m.Target != m.Company
	}
	return len(companies) == 1 && companies[m.Company] && m.Target == ""
}

// permits 每次独立核实操作者的原单授权和自然人回避。
func (m MoveCase) permits(a ActionAuthority, action string, excluded []string) bool {
	areas := make([]ActionArea, 0, len(m.Changes))
	for _, v := range m.Changes {
		areas = append(areas, v.Area)
	}
	return a.Covers(m.Current.Tenant, action, areas, false) && a.Independent(excluded)
}

// cancel 首人请求不占执行权，另一人须对着同一份取消申请核对。
func (m MoveCase) cancel(a MoveAction) (MoveDecision, error) {
	authorized := m.permits(a.Actor, a.Action, []string{m.Person})
	// 已绑定此申请的第二人签署失效须作废。普通越权请求不得破坏他人的未决申请。
	if a.Action == "CANCEL" && a.Decision > 0 && a.Decision == m.pendingID() && a.Signed != "" && (!authorized || a.Actor.Basis != a.Signed) {
		return MoveDecision{Action: "VOID_CANCEL", State: "READY", Invalidate: a.Decision}, nil
	}
	if a.Decision < 1 || !authorized {
		return MoveDecision{}, orgfacts.ErrForbidden
	}
	if a.Action == "PROPOSE" && m.Pending == nil && strings.TrimSpace(a.Reason) != "" {
		first := MoveProposal{Version: m.Current, ID: a.Decision, Root: a.Actor.Root, Principal: a.Actor.Principal, Basis: a.Actor.Basis, Reason: a.Reason}
		return MoveDecision{Action: "PROPOSE", State: "READY", Pending: &first}, nil
	}
	// 只允许第二人对同一申请核准。
	if a.Action != "CANCEL" || m.Pending == nil || a.Decision != m.Pending.ID {
		return MoveDecision{}, orgfacts.ErrConflict
	}
	return m.confirmCancel(a)
}

// confirmCancel 只有本次有效的独立双人确认可以直接关闭未执行异动。
func (m MoveCase) confirmCancel(a MoveAction) (MoveDecision, error) {
	p := m.Pending
	same := p.Version == m.Current && p.Root == a.Proposer.Root && p.Basis == a.Proposer.Basis && p.Principal == a.Proposer.Principal
	if !same || strings.TrimSpace(p.Reason) == "" || !m.permits(a.Proposer, "PROPOSE", []string{m.Person}) {
		return MoveDecision{Action: "VOID_CANCEL", State: "READY", Invalidate: p.ID}, nil
	}
	// 非本人独立复核，双方的委托人也不能重合。
	if !a.Actor.Independent([]string{p.Root, p.Principal}) {
		return MoveDecision{}, orgfacts.ErrForbidden
	}
	return MoveDecision{Action: "CANCEL", State: "TERMINATED", ReleaseRevision: m.Current.Revision}, nil
}

// day 不能按应用机器的默认时区推断是否已到期。
func (f MoveFacts) day() (string, error) {
	if f.At.IsZero() || f.Zone == "" || f.Zone == "Local" {
		return "", orgfacts.ErrInvalid
	}
	loc, err := time.LoadLocation(f.Zone)
	if err != nil {
		return "", orgfacts.ErrInvalid
	}
	return f.At.In(loc).Format(time.DateOnly), nil
}

// confirm 只有取得执行权才关闭取消。仅等核号、原资格或未到日不作受阻。
func (m MoveCase) confirm(f MoveFacts, a MoveAction) (MoveDecision, error) {
	if !m.permits(a.Actor, "CONFIRM", []string{m.Person}) {
		return MoveDecision{}, orgfacts.ErrForbidden
	}
	day, err := f.day()
	if err != nil {
		return MoveDecision{}, err
	}
	if day < m.Due || !f.Eligible {
		return MoveDecision{Action: "WAIT", State: "READY", Pending: m.Pending}, nil
	}
	return MoveDecision{Action: "CONFIRM", State: "CHECKING", Invalidate: m.pendingID()}, nil
}

// pendingID 不为没有首人申请的原单补造取消记录。
func (m MoveCase) pendingID() int64 {
	if m.Pending != nil {
		return m.Pending.ID
	}
	return 0
}
