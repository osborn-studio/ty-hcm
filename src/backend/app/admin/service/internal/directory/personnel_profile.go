// 资料更正使用独立一步审批表单，与入职、合拆及其他异动分开识别。
package directory

// profilePayload 保存审批所需的资料类别，敏感内容只经受控引用关联。
type profilePayload struct {
	Field string // NAME 或 ID
}

// profileEditFields 按申请字段生成最小授权清单，不能夹带手机、银行卡或工资。
func profileEditFields(field string) map[string]string {
	if field == "ID" {
		return map[string]string{"identity.kind": "write", "identity.number": "write", "identity.photo": "write", "changeProof": "original"}
	}
	return map[string]string{"name": "write", "changeProof": "original"}
}

// profileReadFields 终审必须同时看到变更字段、对应原件及独立证明。
func profileReadFields(field string) map[string]string {
	out := profileEditFields(field)
	for key, use := range out {
		if use == "write" {
			out[key] = "read"
		}
	}
	return out
}
