// 代录身份和时刻取自本次实际办理，确认与异议始终针对同一份内容。
package per

import (
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// ProxyRecord 当前代录内容的决定，历次决定由证据表追加保留。
type ProxyRecord struct {
	Reopened   bool      `json:",omitempty"` // 受控重开资料，复用确认而非伪记代录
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

// ProxyRenewal 共用资料换版时由原单记录的待重核起点，不能由提交方指定。
type ProxyRenewal struct {
	Revision int64 // 原业务修订
	Owner    int64 // 换版时的经办代
	Fill     int64 // 换版前的填写代
}

// ProxyAction 针对已锁原单当前版本，报错与核实说明只传引用。
type ProxyAction struct {
	Handler   string     // 原单核实责任人，接手后与历史代录人分开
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
	return p.reasonHeld()
}

// reasonHeld 未变重开单沿用原说明，其余原因各自须带对应凭据。
func (p ProxyRecord) reasonHeld() bool {
	if p.Reopened && p.Reason == "" && p.ReasonRef == 0 {
		return true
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
	case "DISPUTED", "UPHELD", "CORRECTED", "REOPEN":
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
	if editable && a.Actor == p.Clerk {
		return p.review(a)
	}
	return p.arrivalDecision(a)
}

// arrivalDecision 当面核对不能冲销异议，当前经办核实后保留原代录人。
func (p ProxyRecord) arrivalDecision(a ProxyAction) (ProxyRecord, error) {
	if a.Kind == "WITNESS" && a.Stage == "ARRIVAL" && (p.Response == "UNCONFIRMED" || p.Response == "UPHELD" || p.Response == "CORRECTED") && a.witness(p.Subject) {
		p.Response = "WITNESSED"
		return p, nil
	}
	handler := a.Handler
	if handler == "" {
		handler = p.Clerk
	}
	if a.Stage != "ARRIVAL" || a.Actor != handler || p.Response != "DISPUTED" || a.ReasonRef <= 0 {
		return ProxyRecord{}, orgfacts.ErrInvalid
	}
	// 核实无误仍需本人认可，查实有误只记录须另办终止重开。
	if a.Kind == "UPHOLD" {
		return p.review(a)
	}
	if a.Kind == "REOPEN" {
		p.Response = "REOPEN"
		return p, nil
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

// witness 逐项核实全部必核项，登记表和材料按本单实际存在项一并核实。
func (a ProxyAction) witness(subject string) bool {
	r := a.Right
	if r.Request.Actor != a.Actor || r.Request.Action != "inPerson" || r.Access.Subject != subject {
		return false
	}
	// 必核项必须齐全，登记表和材料仅在本人列出时纳入。
	hasReg, hasMat := slices.Contains(a.Checked, "registration"), slices.Contains(a.Checked, "materials")
	if !sameReviewItems(EntryReviewItems(hasReg, hasMat), a.Checked) {
		return false
	}
	// 授权来源覆盖本人基本资料，证件有效期和混合材料不作为独立来源。
	r.Access.Sources = EntryReviewFields(false, false)
	return r.Access.AllowsVersion(r.Request, r.Grants, r.Matrix)
}

// sameReviewItems 逐项核对项目集合，允许派生项但不能重复或缺失。
func sameReviewItems(want, got []string) bool {
	if len(want) != len(got) {
		return false
	}
	seen := make(map[string]bool, len(got))
	// 重复项目视为不完整清单。
	for _, key := range got {
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	// 每个必核项目都必须出现。
	for _, key := range want {
		if !seen[key] {
			return false
		}
	}
	return true
}
