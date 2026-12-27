// 代录身份和时刻取自本次实际办理，确认与异议始终针对同一份内容。
package per

import (
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// ProxyRecord 当前代录内容的决定，历次决定由证据表追加保留。
type ProxyRecord struct {
	Subject    string    // 被代录的本人
	Clerk      string    // 本次代录人
	Recorded   time.Time // 实际代录时间
	Reason     string    // 代录原因类别
	ReasonRef  int64     // 其他说明引用
	Response   string    // 本人或当面结论
	OwnerEpoch int64     // 当前经办代
	FillEpoch  int64     // 当前填写代
	Edition    int64     // 代录资料版
}

// ProxyAction 针对已锁原单当前版本，报错与核实说明只传引用。
type ProxyAction struct {
	Kind      string     // 确认、报错、修改、核实或当面核对
	Actor     string     // 实际办理人
	Stage     string     // 当前步骤
	ReasonRef int64      // 本次受控说明
	Right     EntryRight // 当面核对的实际授权
	Checked   []string   // 实际逐项核实的叶子
}

// Current 转交、重派、改动之一即失效。
func (p ProxyRecord) Current(owner, fill, edition int64) bool {
	if owner <= 0 || fill <= 0 || edition <= 0 || p.OwnerEpoch != owner || p.FillEpoch != fill || p.Edition != edition {
		return false
	}
	if p.Recorded.IsZero() || p.Clerk == p.Subject || !independentPerson(p.Subject) || !independentPerson(p.Clerk) {
		return false
	}
	return p.Reason == "NO_LOGIN" || p.Reason == "NO_COMPUTER" || p.Reason == "OTHER" && p.ReasonRef > 0
}

// Label 展示当前状态，核实无误仍须本人认可。
func (p ProxyRecord) Label() string {
	switch p.Response {
	case "CONFIRMED":
		return "本人已确认"
	case "WITNESSED":
		return "已当面核对"
	case "DISPUTED", "UPHELD", "CORRECTED":
		return "本人说有误"
	case "UNCONFIRMED":
		return "本人未确认"
	}
	return ""
}

// CanSubmit 未确认可送审，未解决的异议不能送审。
func (p ProxyRecord) CanSubmit() bool {
	return p.Current(p.OwnerEpoch, p.FillEpoch, p.Edition) && (p.Response == "UNCONFIRMED" || p.Response == "CONFIRMED" || p.Response == "WITNESSED")
}

// Ready 到岗须有本人确认或有效当面证据。
func (p ProxyRecord) Ready() bool { return p.CanSubmit() && p.Response != "UNCONFIRMED" }

// Decide 外层先核办理权限，再区分本人意见和经办核实。
func (p ProxyRecord) Decide(a ProxyAction) (ProxyRecord, error) {
	if !p.Current(p.OwnerEpoch, p.FillEpoch, p.Edition) || p.Label() == "" {
		return ProxyRecord{}, orgfacts.ErrInvalid
	}
	editable := a.Stage == "VERIFY" || a.Stage == "RETURNED"
	if !editable && !slices.Contains([]string{"PENDING", "ARRIVAL"}, a.Stage) {
		return ProxyRecord{}, orgfacts.ErrInvalid
	}
	// 本人和经办分别办理，核实无误也必须由本人作最后决定。
	if a.Actor == p.Subject {
		return p.respond(a)
	}
	if a.Kind == "WITNESS" && a.Stage == "ARRIVAL" && p.Response == "UNCONFIRMED" && a.witness(p.Subject) {
		p.Response = "WITNESSED"
		return p, nil
	}
	if editable && a.Actor == p.Clerk {
		return p.review(a)
	}
	return ProxyRecord{}, orgfacts.ErrInvalid
}

// respond 已提出的异议不得自行跳过核实。
func (p ProxyRecord) respond(a ProxyAction) (ProxyRecord, error) {
	switch {
	case a.Kind == "DISPUTE" && a.ReasonRef > 0:
		p.Response = "DISPUTED"
	case a.Kind == "CONFIRM" && p.Response != "DISPUTED":
		p.Response = "CONFIRMED"
	default:
		return ProxyRecord{}, orgfacts.ErrInvalid
	}
	return p, nil
}

// review 本人有异议时须查明后留核实说明或逐项纠正。
func (p ProxyRecord) review(a ProxyAction) (ProxyRecord, error) {
	if a.Kind == "EDIT" {
		return p.edit(a.ReasonRef)
	}
	if a.Kind != "UPHOLD" || a.ReasonRef <= 0 || p.Response != "DISPUTED" {
		return ProxyRecord{}, orgfacts.ErrInvalid
	}
	p.Response = "UPHELD"
	return p, nil
}

// edit 本人有异议时保留重认义务，不能靠再改一次清除。
func (p ProxyRecord) edit(reason int64) (ProxyRecord, error) {
	if !p.CanSubmit() {
		if reason <= 0 {
			return ProxyRecord{}, orgfacts.ErrInvalid
		}
		p.Response = "CORRECTED"
	} else {
		p.Response = "UNCONFIRMED"
	}
	p.Edition++
	if p.Edition <= 0 {
		return ProxyRecord{}, orgfacts.ErrInvalid
	}
	return p, nil
}

// witness 逐项核实全部证件、联系方式和银行卡，以单份获权为准。
func (a ProxyAction) witness(subject string) bool {
	all := []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.holder", "bank.photo"}
	r := a.Right
	if r.Request.Actor != a.Actor || r.Request.Action != "inPerson" || r.Access.Subject != subject || !sameEntryFields(all, a.Checked) {
		return false
	}
	r.Access.Sources = all
	return r.Access.AllowsVersion(r.Request, r.Grants, r.Matrix)
}
