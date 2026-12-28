// 经办人工核验已迁到逐项核验入口，本文件只保留识别提示与比对版本类型。
package per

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
