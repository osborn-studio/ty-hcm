// 只有原资格、服务和受控依据仍可复核时才能真正派发。
package per

import "go-wind-admin/app/admin/service/internal/flow"

// EntryGate 每条指令按派发当时的企业与原绑定独立核实。
type EntryGate struct {
	Original     flow.Actor // 受理冻结身份
	Current      flow.Actor // 当前原成员
	Active       bool       // 账号、成员和原绑定仍有效
	Granted      bool       // 原经办仍有完整授权
	OwnerCause   string     // 仅已批准的登记入职核实原经办停用或离职
	Service      bool       // 处理方已核对本企业本指令
	Frozen       bool       // 受理资料未改变
	Dependencies bool       // 实际到岗等依赖有效
	Permanent    bool       // 已有不可恢复的核准证明
}

// ExcusedEntryOwner 已批准入职只豁免两种服务端已核实的事由。
func ExcusedEntryOwner(cause string) bool {
	return cause == "LEFT" || cause == "DISABLED"
}

// InitiatorReady 无论是否接手，原指令必须可追溯到完整的提交身份。异动和离职一律按原资格核查。
func (g EntryGate) InitiatorReady(handler string) bool {
	a := g.Original
	if a.MemberID == 0 || a.BindingID <= 0 || a.PersonKey == "" {
		return false
	}
	if handler == "PER_ENTRY" && ExcusedEntryOwner(g.OwnerCause) {
		return true
	}
	return g.Current == a && g.Active && g.Granted
}

// GateEntry 用受控复核结果重建资格，其余状态和版本规则复用公共执行逻辑。
func GateEntry(e flow.Execution, c flow.Command, g EntryGate) (flow.Execution, error) {
	if !personnelHandler(e.Identity.HandlerCode) {
		return e, flow.ErrInvalid
	}
	bound := g.Original.PersonKey == e.InitiatorKey && g.InitiatorReady(e.Identity.HandlerCode)
	c.InitiatorKey, c.Permanent = g.Original.PersonKey, g.Permanent
	c.Eligible = bound && g.Service && g.Frozen && g.Dependencies && !g.Permanent
	return flow.Execute(e, c)
}
