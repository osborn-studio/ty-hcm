// 现场查验、HR 当面核对和本人答复分别留证，不能互相替代处理异议。
package service

import (
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Meeting 当面核对记录由已核对完整内容的 HR 留下。
type Meeting struct {
	By      ReviewStamp      // 实际逐项核对人
	Proof   int64            // 本次核实依据
	At      time.Time        // 核对时间
	Version int64            // 实际核对的资料版
	Items   map[string]int32 // 各项确认代次
}

// complete 当面核对必须包含本版全部项，不能仅凭一个勾选放行。
func (m Meeting) complete(v EntryVerification) bool {
	keys := v.Items()
	if !m.By.valid() || m.Proof <= 0 || m.At.IsZero() || m.Version != v.Version || len(m.Items) != len(keys) {
		return false
	}
	for _, key := range keys {
		if m.Items[key] <= 0 || m.Items[key] != v.generation(key) {
			return false
		}
	}
	return true
}

// Meet “有误”即便已写说明也不能用当面核对代本人认可。
func (v *EntryVerification) Meet(a ReviewActor, m Meeting) error {
	if v.Mode != "PROXY" || v.Stage != "PENDING_ARRIVAL" || v.Answer.State != "" {
		return roles.ErrConflict
	}
	if !a.Handle || !a.Card || !a.Original || !a.Meet || a.Stamp() != m.By || !m.complete(*v) {
		return roles.ErrForbidden
	}
	m.Items = maps.Clone(m.Items)
	v.Meeting = m
	return nil
}

// Confirmed 本人认可与当前内容同版且不存在未决异议。
func (v EntryVerification) Confirmed() bool {
	a := v.Answer
	return a.State == "" && a.Accepted == v.Version && v.Version > 0 && a.Person.Access > 0 && a.Person.Binding > 0 && a.Person.Epoch > 0
}

// MayArrive 只判资料前提，查验人还须单独具备当前现场权限。
func (v EntryVerification) MayArrive(a ReviewActor) bool {
	return a.Arrival && a.Stamp().valid() && v.Stage == "PENDING_ARRIVAL" && v.arrivalAccepted()
}

// arrivalAccepted 本人及现场异议在查验和续办时都须重新核对。
func (v EntryVerification) arrivalAccepted() bool {
	if v.Answer.State != "" || v.ArrivalIssue {
		return false
	}
	return v.Mode == "SELF" || v.Mode == "PROXY" && (v.Confirmed() || v.Meeting.complete(v))
}

// ConfirmationLabel 送审时即使未确认也必须如实显示。
func (v EntryVerification) ConfirmationLabel() string {
	if v.Answer.State != "" {
		return "本人说有误"
	}
	if v.Confirmed() {
		return "本人已确认"
	}
	if v.Meeting.complete(v) {
		return "已当面核对"
	}
	return "本人未确认"
}

// DisputeAction 审批中不得改稿，已批查实错误只能终止重开。
func (v EntryVerification) DisputeAction() string {
	if v.Answer.State == "" {
		return ""
	}
	switch v.Stage {
	case "APPROVING", "APPROVAL_BLOCKED", "DATE_APPROVING":
		return "WITHDRAW"
	default:
		return v.Answer.State
	}
}

// Resolve 写明核实结果后仍等本人认可，不能替本人决定。
func (v *EntryVerification) Resolve(a ReviewActor, reason string, wrong bool) error {
	if v.DisputeAction() != "CHECK" || a.Stamp() != v.Owner || !a.Handle || !a.Original || !a.Card || !v.Owner.valid() {
		return roles.ErrForbidden
	}
	note, ok := per.ProfileText(reason, 500)
	if !ok {
		return roles.ErrInvalid
	}
	// 已批准且确定资料错误，由独立终止及重开流程承接。
	if wrong && v.Stage != "PENDING_ARRIVAL" {
		return roles.ErrConflict
	}
	v.Answer.Finding, v.Answer.CheckedBy, v.Answer.State = note, a.Stamp(), "ACCEPT"
	if wrong {
		v.Answer.State = "REOPEN"
	}
	return nil
}

// FlagArrival 查验人指出对不上，原单仍待到岗且不得办理。
func (v *EntryVerification) FlagArrival(a ReviewActor, reason string) error {
	note, ok := per.ProfileText(reason, 500)
	if !ok || !a.Arrival || !a.Stamp().valid() || v.Stage != "PENDING_ARRIVAL" || v.ArrivalIssue {
		return roles.ErrForbidden
	}
	v.ArrivalIssue, v.ArrivalBy, v.ArrivalNote = true, a.Stamp(), note
	return nil
}

// ResolveArrival 仅处理现场查验人所报问题，不能清除本人异议或变动批准内容。
func (v *EntryVerification) ResolveArrival(a ReviewActor, reason string) error {
	note, ok := per.ProfileText(reason, 500)
	if !ok || !v.ArrivalIssue || !a.Handle || !a.Original || !a.Stamp().valid() || a.Stamp() != v.Owner || v.Stage != "PENDING_ARRIVAL" {
		return roles.ErrForbidden
	}
	v.ArrivalIssue, v.ArrivalBy, v.ArrivalNote = false, a.Stamp(), note
	return nil
}

// resetAnswer 旧确认一律失效；异议中未改的项继续留待核实。
func (v *EntryVerification) resetAnswer(changed []string) {
	v.Meeting = Meeting{}
	v.Answer.Accepted = 0
	if v.Answer.State != "CHECK" {
		return
	}
	// 本次不相关的项目继续保留异议。
	var pending []string
	for _, key := range v.Answer.Keys {
		if !slices.Contains(changed, key) {
			pending = append(pending, key)
		}
	}
	v.Answer.Keys = pending
	if len(pending) == 0 {
		v.Answer.State = "ACCEPT"
	}
}

// Reassign 仅变更接手身份和下一代依据，不产生新的审批或替换原审批人。
func (v *EntryVerification) Reassign(a ReviewActor) error {
	if !a.Handle || !a.Stamp().valid() || a.Stamp() == v.Owner {
		return roles.ErrForbidden
	}
	v.Owner = a.Stamp()
	v.resetAnswer(nil)
	v.invalidate(v.Items())
	v.Version++
	return nil
}
