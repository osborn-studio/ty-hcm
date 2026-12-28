// 离职只判当前逐日事项的暂缓原因和经办方式，沿用交接侧的来源、日键及更正链。
package perstore

import (
	"math"
	"strings"

	"go-wind-admin/app/admin/service/internal/roles"
)

// exitFollowupSource 由逐日交接的 FollowupSource 提供稳定键，不用离职单号替代。
type exitFollowupSource interface {
	// ItemKey 按锁内查实的首次来源定位原项。
	ItemKey() (string, error)
}

// exitFollowupRef 取逐日交接当前版本，日期由工作地自然日拆分结果给出。
type exitFollowupRef struct {
	item    string // 原始稳定事项。
	period  string // 当地日键或无期间标记。
	id      int64  // 前件行号。
	edition int64  // 明细版次。
	version int64  // 并发更新版本。
}

// exitFollowup 仅从当前有效明细和已核回执还原，不用离职确认代替交接。
type exitFollowup struct {
	ref        exitFollowupRef // 本次跟进的现行明细。
	owner      uint32          // 此项当前负责人。
	kind       string          // 工资结清、争议或其他独立事项。
	status     string          // 逐日交接的实际处理状态。
	proof      string          // 当前结论的受控依据，缺失须补核。
	downstream bool            // 已有下游指令，不得人工替代其结论。
}

// hold 只返回本项的暂缓原因，所有未结事项须分别保留。
func (f exitFollowup) hold() string {
	switch f.status {
	case "CLOSED":
		// 证明引用已由交接侧核验格式，不能再按更短的业务编号校验。
		if strings.TrimSpace(f.proof) != "" {
			return ""
		}
	case "PENDING", "ACCEPTED":
		if f.kind == "SETTLEMENT" || f.kind == "DISPUTE" {
			return f.kind
		}
	}
	return "VERIFY"
}

// exitFollowupEdit 当前负责人只能办理本人的指定明细。
type exitFollowupEdit struct {
	source   exitFollowupSource // 经归属和权限检查的原来源。
	expected exitFollowupRef    // 申请所见版本，不能越过期间或前件。
	actor    exitParty          // 当次获权人及实际绑定。
	action   string             // 人工完成或追加更正。
	proof    string             // 核实意见的证据引用。
	key      string             // 本次更正的独立凭据。
}

// exitFollowupDecision 交给原交接事务核实更正凭据是否已采用，重放只回查旧结果。
type exitFollowupDecision struct {
	action  string          // 完成本项或追加新版本。
	prior   exitFollowupRef // 所据的原行、期间及并发版本。
	edition int64           // 完成不升版，更正只追加下一版。
	key     string          // 同一更正换请求号仍使用原凭据。
	proof   string          // 仅交付本次依据。
}

// decide 已完成后不允许覆盖原结论，人工补核也不能提前结清待查的下游项。
func (f exitFollowup) decide(q exitFollowupEdit) (exitFollowupDecision, error) {
	a := q.actor.actor
	if !q.actor.authorized || a.MemberID == 0 || f.owner != a.MemberID || a.BindingID < 1 || !keys(a.PersonKey) {
		return exitFollowupDecision{}, roles.ErrForbidden
	}
	// 缺少本次依据或所见前件已变时拒绝。
	if q.source == nil || strings.TrimSpace(q.proof) == "" || f.ref != q.expected || f.ref.id < 1 || f.ref.version < 1 || f.ref.edition < 1 {
		return exitFollowupDecision{}, roles.ErrConflict
	}
	// 同日不同来源或同来源不同天都不能串用前件。
	item, err := q.source.ItemKey()
	if err != nil {
		return exitFollowupDecision{}, err
	}
	if item != f.ref.item || !keys(item, f.ref.period) {
		return exitFollowupDecision{}, roles.ErrConflict
	}
	return f.edit(q)
}

// edit 结清后仅允许另附更正依据，交接侧继续核对差额及下游回执。
func (f exitFollowup) edit(q exitFollowupEdit) (exitFollowupDecision, error) {
	d := exitFollowupDecision{prior: f.ref, edition: f.ref.edition, proof: q.proof, key: q.key}
	switch {
	case q.action == "CLOSE" && !f.downstream && q.key == "" && ManualCloseAllowed(f.status, f.kind, f.proof, q.proof):
		d.action = "CLOSE"
	case q.action == "CORRECT" && f.hold() == "" && keys(q.key) && d.edition < math.MaxInt64:
		d.action, d.edition = "APPEND", d.edition+1
	default:
		return exitFollowupDecision{}, roles.ErrConflict
	}
	return d, nil
}

// ManualCloseAllowed 人工待办沿用原规则，离职待核项须由责任人另附核验结果。
func ManualCloseAllowed(status, kind, prior, proof string) bool {
	if status == "PENDING" {
		return true
	}
	if status != "VERIFY" || strings.TrimSpace(proof) == "" || proof == prior {
		return false
	}
	switch kind {
	case "SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "DISPUTE", "SECONDMENT", "PAY":
		return true
	}
	return false
}
