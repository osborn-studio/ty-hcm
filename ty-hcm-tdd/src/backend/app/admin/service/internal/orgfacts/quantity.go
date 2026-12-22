// 份额使用组织统计的核准精度，避免人事输入与汇总采用不同的舍入规则。
package orgfacts

// ValidateQuantity 在录入前检查原文能否由现有定点计算无损采用。
func ValidateQuantity(raw string) error {
	_, err := fixed(raw)
	return err
}
