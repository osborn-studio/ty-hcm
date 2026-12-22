// 员工任职与组织实际汇总共用同一份额规则。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// Quantity 校验原始全职当量，保留核准精度和明确填写的零。
func Quantity(raw string) (string, error) {
	// 未核量保留待核状态，不能以零计入。
	if raw == "" {
		return "", orgfacts.ErrMissing
	}
	// 组织汇总的定点语法与精度是唯一判定来源。
	if err := orgfacts.ValidateQuantity(raw); err != nil {
		return "", err
	}
	return raw, nil
}
