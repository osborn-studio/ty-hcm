// 入职逐项核验使用已核身份、逐版原件证据和人工结果，不发起审批或执行入职。
package service

import (
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReviewStamp 冻结实际人员、绑定代次、代理和完整授权。
type ReviewStamp struct {
	Member     int64                 // 成员
	Binding    int64                 // 身份绑定
	Epoch      int64                 // 当前代次
	Actor      string                // 本人自然人
	Principal  string                // 被代理人
	Authority  string                // 授权依据
	Delegation per.ProfileDelegation // 委托双方凭据
}

// ReviewActor 由外层在锁内分别复核每种动作和资料可见性。
type ReviewActor struct {
	Member     int64                 // 当前成员
	Binding    int64                 // 当前绑定
	Epoch      int64                 // 身份代次
	Actor      string                // 核验人
	Principal  string                // 被代理自然人
	Delegation per.ProfileDelegation // 委托依据
	Authority  string                // 授权依据
	Handle     bool                  // 具有入职办理权
	Original   bool                  // 有权看原件
	Card       bool                  // 有权核卡
	Meet       bool                  // 获当面核对权限
	Arrival    bool                  // 仅表示有现场查验权
}

// Stamp 证据不能由另一位有权人拿来使用。
func (a ReviewActor) Stamp() ReviewStamp {
	return ReviewStamp{Member: a.Member, Binding: a.Binding, Epoch: a.Epoch, Actor: a.Actor, Principal: a.Principal, Authority: a.Authority, Delegation: a.Delegation}
}

// valid 双方授权完整性另由核权端判断，此处拒绝缺少人员和代次的回执。
func (a ReviewStamp) valid() bool {
	if a.Member <= 0 || a.Binding <= 0 || a.Epoch <= 0 || a.Actor == "" || a.Authority == "" {
		return false
	}
	if a.Principal == "" {
		return a.Delegation == (per.ProfileDelegation{})
	}
	d := a.Delegation
	return a.Actor != a.Principal && d.ID > 0 && d.Binding > 0 && d.Epoch > 0 && d.Member > 0 && d.Authority != ""
}

// ItemCheck 当前项已核查原件和人工决定。识别信息由受控资料端提供。
type ItemCheck struct {
	Field          string      // 受核项目
	Generation     int32       // 核验代次
	SeenBy         ReviewStamp // 本项原件实际核看人
	Proof          int64       // 本次核看、电话核实或材料核对凭据
	At             time.Time   // 核对时刻
	ExpiredChoice  *bool       // 无到期日记录时的人工判断
	Recognition    string      // 识别提示
	Verified       bool        // 实际人工核实
	Pass           bool        // 通过或退回
	Explanation    string      `json:"-"` // 待密封说明
	OtherOwner     bool        // 已确认异人卡
	OwnerConfirmed bool        // 已向本人核实无印名卡
}

// ItemResult 仅结论和依赖相同才可沿用。
type ItemResult struct {
	ItemCheck      // 未改项保留操作人及核实时间
	Manual    bool // 人工替代识别
}

// EntryVerification 持锁读取当前步骤、已核字段和本人确认依据。
type EntryVerification struct {
	Reopened         bool                  // 未变受控重开，复用代录的确认门槛
	LoginUnavailable bool                  // 本人当前无法登录，由办理端核实
	ArrivalIssue     bool                  // 现场查验有异，与本人异议分开
	ArrivalNote      string                `json:"-"` // 现场核实说明，交外层按项留证
	ArrivalBy        ReviewStamp           // 本次现场报错或核实的实际操作人
	Answer           EntryAnswer           // 当前本人决定与异议
	Meeting          Meeting               // 当前当面证据
	Stage            string                // 当前办理阶段
	Mode             string                // 本人或代录
	Start            string                // 入职日
	ValidThrough     string                // 证件截止日，仅用于确实存有到期日的核验
	Expiry           ExpiryCheck           // 证件有效期结论，改期按结论比对日期
	Version          int64                 // 资料版本
	Owner            ReviewStamp           // 本次办理身份
	Registration     bool                  // 有入职登记表
	Materials        bool                  // 有其他材料
	DuplicateClear   bool                  // 已排除同名或重复冲突
	Generations      map[string]int32      // 逐项有效代次
	Results          map[string]ItemResult // 逐项核验结果
}

// ExpiryCheck 证件有效期只存结论和依据日，不存到期日，也不从旧结论反推日期。
type ExpiryCheck struct {
	State string // CURRENT 没有过期；EXPIRED 已过期，通过须另附重核
	Basis string // 原结论所依据的入职日期
	Day   string // 已按新日期重新核到哪一天，未重核为空
}

// validExpiry 结论枚举与依据日都必须明确，缺一不能当作已核。
func (e ExpiryCheck) validExpiry() bool {
	if _, err := per.BusinessPeriod(e.Basis, ""); err != nil {
		return false
	}
	return e.State == "CURRENT" || e.State == "EXPIRED"
}

// Items 补交非必需项时也对已有材料核验。
func (v EntryVerification) Items() []string {
	return per.EntryReviewItems(v.Registration, v.Materials)
}

// generation 未发生过改变的项目从第一代开始。
func (v EntryVerification) generation(key string) int32 {
	if generation, ok := v.Generations[key]; ok {
		return generation
	}
	return 1
}

// Check 可以由代录人核验自身录入的内容，不能代替实际核看或审批。
func (v *EntryVerification) Check(a ReviewActor, p ItemCheck) error {
	if !v.mayCheck(a, p) {
		return roles.ErrForbidden
	}
	if _, exists := v.Results[p.Field]; exists || p.Generation <= 0 || v.generation(p.Field) != p.Generation || p.Proof <= 0 || p.At.IsZero() {
		return roles.ErrConflict
	}
	if p.Field == "identity.expiry" && p.Pass && p.ExpiredChoice == nil && !v.validDates() {
		return roles.ErrInvalid
	}
	// 不自动接受识别结果，每项都须有核验结论。
	if !p.allowed((v.Expired() || p.ExpiredChoice != nil && *p.ExpiredChoice) && p.Field == "identity.expiry") {
		return roles.ErrInvalid
	}
	if v.Results == nil {
		v.Results = map[string]ItemResult{}
	}
	v.Results[p.Field] = ItemResult{ItemCheck: p, Manual: manualRecognition(p.Recognition)}
	return nil
}

// mayCheck 重派后须重新看，拿别人的通过项或查看凭据都无效。
func (v EntryVerification) mayCheck(a ReviewActor, p ItemCheck) bool {
	if v.Stage != "VERIFY" && v.Stage != "RETURNED" || !a.Handle || !a.Original || !slices.Contains(v.Items(), p.Field) {
		return false
	}
	if strings.HasPrefix(p.Field, "bank.") && !a.Card {
		return false
	}
	return a.Stamp().valid() && a.Stamp() == p.SeenBy && a.Stamp() == v.Owner
}

// allowed 退回必填逐项说明，已查明他人卡无条件拒绝通过。
func (p *ItemCheck) allowed(expired bool) bool {
	reason, ok := per.ProfileText(p.Explanation, 500)
	if !ok && p.Explanation != "" {
		return false
	}
	p.Explanation = reason
	if !p.Pass {
		return ok
	}
	if !p.Verified || p.OtherOwner || expired && !ok {
		return false
	}
	// 无印名卡须向本人核实，单凭识别差异不能自动判异人。
	return p.hasExplanation(ok)
}

// manualRecognition 识别未提供可用结论时，入职核验和换卡复核统一注明人工核对。
func manualRecognition(state string) bool {
	return state == "UNAVAILABLE" || state == "MANUAL" || state == "PENDING"
}

// hasExplanation 识别待处理或不可用时可以人工核对。
func (p ItemCheck) hasExplanation(ok bool) bool {
	if manualRecognition(p.Recognition) {
		return true
	}
	switch p.Recognition {
	case "MATCH":
		return true
	case "EXPIRED", "BLURRED", "DIFFERENCE":
		return ok
	case "UNNAMED":
		return ok && p.OwnerConfirmed && strings.HasPrefix(p.Field, "bank.")
	default:
		return false
	}
}

// Returns 只取当前版本的退回原因，不能把内部通过说明给员工。
func (v EntryVerification) Returns() map[string]string {
	out := map[string]string{}
	for key, item := range v.Results {
		if !item.Pass && item.Generation == v.generation(key) {
			out[key] = item.Explanation
		}
	}
	return out
}

// Ready 仅表示资料项齐全，审批、冲突、工号和编制另在上游检查。
func (v EntryVerification) Ready() bool {
	return (v.Stage == "VERIFY" || v.Stage == "RETURNED") && v.checkedItems()
}

// checkedItems 当前核验依据在送审和审批时都必须逐项有效。
func (v EntryVerification) checkedItems() bool {
	if !v.DuplicateClear || !v.validDates() || v.Answer.State != "" {
		return false
	}
	// 只沿用同一负责人的同代结论。
	for _, key := range v.Items() {
		item := v.Results[key]
		if !item.Pass || item.Field != key || item.Generation != v.generation(key) || item.SeenBy != v.Owner || !item.SeenBy.valid() {
			return false
		}
		if item.Proof <= 0 || item.At.IsZero() || !item.allowed(key == "identity.expiry" && v.Expired()) {
			return false
		}
	}
	return true
}
