// 调薪、异动和跨公司调入共用工资组合判定，只消费已核准的工资组资料。
package directory

import (
	"regexp"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PayAmendment 金额只在授权的本次输入中核验，不进入岗位、切片及错误。
type PayAmendment struct {
	Kind          string   // 调薪、主岗、职级、用工类型或跨公司变动
	Before, After PayTerms // 原待遇与目标工资组的核准组合
	Amount        *string  // 未填和明确填写空串必须区分
}

// PayDifference 对应 0033 的变组和单位币种变化，不能由前端自行声明。
type PayDifference struct {
	GroupChange bool // 更换工资组
	UnitChange  bool // 单位或币种变化
	NewAmount   bool // 必须核实调薪资格
}

// Difference 只改金额不得切岗，换单位或币种必须同单核准新金额。
func (a PayAmendment) Difference() (PayDifference, error) {
	if !a.validKind() || !a.Before.valid() || !a.After.valid() {
		return PayDifference{}, roles.ErrInvalid
	}
	d := PayDifference{GroupChange: a.Before.Group != a.After.Group, UnitChange: a.Before.Unit != a.After.Unit || a.Before.Currency != a.After.Currency}
	d.NewAmount = a.Kind == "PAY" || d.UnitChange
	// 只换组且单位和币种未变时，不允许借此改写金额。
	if d.NewAmount != (a.Amount != nil) || a.Amount != nil && !per.ValidSalaryAmount(*a.Amount) {
		return PayDifference{}, roles.ErrInvalid
	}
	return d, nil
}

// validKind 只允许独立调薪或带有工资组合的正式异动。
func (a PayAmendment) validKind() bool {
	switch a.Kind {
	case "PAY":
		return a.Before == a.After
	case "MOVE", "PROMOTE", "TYPE", "TRANSFER":
		return true
	}
	return false
}

// payCurrency 只允许资料中已核准的三位大写币种码。
var payCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// valid 按原核准值验键，拒绝控制字符、空项和被裁剪过的名称。
func (t PayTerms) valid() bool {
	return moveKeys(t.Group, t.Payor, t.Unit) && payCurrency.MatchString(t.Currency)
}
