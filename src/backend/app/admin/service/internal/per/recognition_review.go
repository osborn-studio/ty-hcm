// 经办 HR 逐项核实，原材料和说明不进入无资料权的展示。
package per

import (
	"strings"
	"unicode"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// PhotoReview 只由获权者在查看本版照片后填写。
type PhotoReview struct {
	RequestKey string      // 本次核验请求标识，重试沿用原号。
	Choice     string      // PASS 或 RETURN
	Checked    bool        // 已人工对照该项
	Reason     string      `json:"-"` // 异常核实说明或退回原因
	Owner      string      // 持卡人核实方式或已核实为他人
	Finding    PhotoResult // 人工新发现的差异
}

// Instruction 给 HR 指明逐项核对位置，含其他证件实物复查。
func (h PhotoHint) Instruction() string {
	if h.Field == CardHolder {
		const verify = "无需重拍，请联系本人核实并写明核实方式"
		switch h.Result {
		case Unprinted:
			return h.Source + "（卡上没有姓名），" + verify
		case NoReading, Obscured:
			return "请人工核对" + h.Source + "，确认卡上是否印有姓名。未印姓名时" + verify
		}
	}
	if h.Result == NoReading || h.Result == NoComparison {
		return "请人工核对" + h.Source
	}
	return h.Source + "（" + string(h.Result) + "）"
}

// Validate 已识别和转人工均须显式选择；任何退回必须有原因。
func (r PhotoReview) Validate(h PhotoHint) error {
	if !r.Checked || !h.known() || !r.validFinding(h.Field) || !r.validOwner(h.Field) {
		return orgfacts.ErrInvalid
	}
	reason := strings.TrimSpace(r.Reason)
	required := r.Choice == "RETURN" || h.Exception() || r.Finding != "" || r.Owner == "MISREAD"
	if (required || r.Reason != "") && (strings.ContainsFunc(r.Reason, unicode.IsControl) || !validPhotoText(reason, 500)) {
		return orgfacts.ErrInvalid
	}
	// 确认他人卡时只允许退回。
	if r.Choice == "RETURN" {
		return nil
	}
	if r.Choice != "PASS" || !r.ownerChecked(h) {
		return orgfacts.ErrInvalid
	}
	return nil
}

// known 阻断未知结果进入通过路径。
func (h PhotoHint) known() bool {
	if (PhotoTarget{Field: h.Field}).Source() == "" {
		return false
	}
	switch h.Result {
	case Unprinted:
		return h.Field == CardHolder
	case CurrentID, ExpiredID:
		return h.Field == IDExpiry
	// 电话核实属于不用比对项。
	case NoComparison:
		return h.Field == PhoneCheck
	case Same, Different:
		return h.Field != IDExpiry && h.Field != PhoneCheck
	case Obscured, NoReading:
		return h.Field != PhoneCheck
	}
	return false
}

// validFinding 人工补充只能加严原比对要求。
func (r PhotoReview) validFinding(f PhotoField) bool {
	if r.Finding == "" {
		return true
	}
	h := PhotoHint{Field: f, Result: r.Finding}
	return h.known() && h.Exception()
}

// validOwner 拒绝未定义的核实方式和非持卡人字段夹带的说明。
func (r PhotoReview) validOwner(field PhotoField) bool {
	if r.Owner == "" {
		return true
	}
	return field == CardHolder && (r.Owner == "SELF" || r.Owner == "CONTACTED" || r.Owner == "MISREAD" || r.Owner == "OTHER")
}

// ownerChecked 无姓名卡须向本人核实，读成他人的只能说明误读后通过。
func (r PhotoReview) ownerChecked(h PhotoHint) bool {
	if h.Field != CardHolder {
		return r.Owner == ""
	}
	if h.Result == Unprinted || r.Finding == Unprinted {
		return r.Owner == "CONTACTED"
	}
	if h.Result == Different || r.Finding == Different {
		return r.Owner == "MISREAD"
	}
	return r.Owner == "SELF" || r.Owner == "CONTACTED" || r.Owner == "MISREAD"
}

// PhotoVersion 依据摘要由业务方绑定当前字段及关联版本，含姓名或入职日等依赖。
type PhotoVersion struct {
	Field   PhotoField // 资料项
	Asset   int64      // 已归属原件
	Edition int64      // 照片版
	Basis   string     // 当前业务依据摘要
}

// Valid 只允许照片字段、正编号和完整摘要。
func (v PhotoVersion) Valid() bool {
	return v.Field != PhoneCheck && (PhotoTarget{Field: v.Field}).Source() != "" && v.Asset > 0 && v.Edition > 0 && validMaterialDigest(v.Basis)
}

// PhotoConclusion 当前单据锁内提取的最新人工核实结论。
type PhotoConclusion struct {
	PhotoVersion        // 原核对版本
	Choice       string // 人工结论
}

// VerifiedPhotos 仅汇总本卡七个字段，不代替其余审批前置检查。
func VerifiedPhotos(required []PhotoVersion, reviews []PhotoConclusion) string {
	if len(required) != 7 || len(reviews) != 7 {
		return ""
	}
	passed := make(map[PhotoField]PhotoVersion, len(required))
	for _, r := range reviews {
		if r.Choice != "PASS" || !r.Valid() {
			return ""
		}
		passed[r.Field] = r.PhotoVersion
	}
	// 重复字段不能抵消漏项，改版、重拍和关联内容变化都要重新核验。
	for _, key := range required {
		if !key.Valid() || passed[key.Field] != key {
			return ""
		}
		delete(passed, key.Field)
	}
	return "已核验"
}
