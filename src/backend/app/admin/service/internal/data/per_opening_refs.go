// 名单等值引用只在企业内按用途匹配，不保存或输出敏感原文。
package data

import "fmt"

// OpeningPayTerms 是一行已核准待遇的等值比较输入。
type OpeningPayTerms struct {
	Group    string // 工资组
	Currency string // 币种
	Unit     string // 计薪单位
	Policy   int64  // 核准工资组合版本
	Amount   string // 已核准十进制原文
}

// OpeningProfileRef 按用途计算个人现值的等值引用。
func OpeningProfileRef(keys *SecretKeys, field string, plain []byte) (string, error) {
	if field != "NAME" && field != "PHONE" && field != "CARD" {
		return "", errSecret
	}
	return keys.OpeningRef(field, plain)
}

// OpeningCardRef 将开户银行和卡号规范化成同一等值引用。
func OpeningCardRef(keys *SecretKeys, bank, number string) (string, error) {
	if bank == "" || number == "" {
		return "", errSecret
	}
	return keys.OpeningRef("CARD", []byte(bank+"\x1f"+number))
}

// OpeningPayRef 绑定工资组、币种、单位、政策版和金额作为一致性引用。
func OpeningPayRef(keys *SecretKeys, terms OpeningPayTerms) (string, error) {
	if terms.Group == "" || terms.Currency == "" || terms.Unit == "" || terms.Policy <= 0 || terms.Amount == "" {
		return "", errSecret
	}
	raw := fmt.Sprintf("%s\x1f%s\x1f%s\x1f%d\x1f%s", terms.Group, terms.Currency, terms.Unit, terms.Policy, terms.Amount)
	return keys.OpeningRef("PAY", []byte(raw))
}
