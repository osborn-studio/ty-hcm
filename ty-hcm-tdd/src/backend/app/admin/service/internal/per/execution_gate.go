// 只有原资格、服务和受控依据仍可复核时才能真正派发。
package per

import "go-wind-admin/app/admin/service/internal/flow"

// EntryGate 每条指令按派发当时的企业与原绑定独立核实。
type EntryGate struct {
	Original     flow.Actor // 受理冻结身份
	Current      flow.Actor // 当前原成员
	Active       bool       // 账号、成员和原绑定仍有效
	Granted      bool       // 原经办仍有完整授权
	Service      bool       // 处理方已核对本企业本指令
	Frozen       bool       // 受理资料未改变
	Dependencies bool       // 实际到岗等依赖有效
	Permanent    bool       // 已有不可恢复的核准证明
}

// GateEntry 用受控复核结果重建资格，其余状态和版本规则复用公共执行逻辑。
func GateEntry(e flow.Execution, c flow.Command, g EntryGate) (flow.Execution, error) {
	if e.Identity.HandlerCode != entryHandlerCode {
		return e, flow.ErrInvalid
	}
	a := g.Original
	bound := a.MemberID > 0 && a.BindingID > 0 && a.PersonKey == e.InitiatorKey && a == g.Current
	c.InitiatorKey, c.Permanent = g.Current.PersonKey, g.Permanent
	c.Eligible = bound && g.Active && g.Granted && g.Service && g.Frozen && g.Dependencies && !g.Permanent
	return flow.Execute(e, c)
}
