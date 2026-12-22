// 支援父段只核验已加载的组织事实，不修改输入或访问外部服务。
package perstore

import (
	"math/big"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CheckSecondmentParent 核验一段支援及其实际父段。
func CheckSecondmentParent(child, parent orgfacts.Assignment, sourceSeat string) error {
	// 段种、门店、段号和实际身份必须先完全一致。
	if !validSecondmentIdentity(child, parent) {
		return roles.ErrConflict
	}
	// 接收方必须引用原占用，并持有自己的岗位、名额和占用凭据。
	if !validSecondmentCredentials(child, parent, sourceSeat) {
		return roles.ErrConflict
	}
	// 支援沿用父段的份额、精确数量和支付责任。
	if !sameSecondmentTerms(child, parent) {
		return roles.ErrConflict
	}
	// 子段必须是严格有限期间，并完全落在父段的半开区间内。
	if !validSecondmentPeriods(child.Period, parent.Period) {
		return roles.ErrConflict
	}
	return nil
}

// validSecondmentPeriods 核对严格期间及含起不含止的完整覆盖。
func validSecondmentPeriods(child, parent orgfacts.Period) bool {
	if !validSecondmentPeriod(child, true) || !validSecondmentPeriod(parent, false) {
		return false
	}
	return parent.From <= child.From && (parent.Until == "" || child.Until <= parent.Until)
}

// validSecondmentPeriod 校验真实公历日、可选开放上界及正长度区间。
func validSecondmentPeriod(period orgfacts.Period, finite bool) bool {
	from, err := time.Parse(time.DateOnly, period.From)
	// 起点须为严格补零且真实存在的正年份日期。
	if err != nil || from.Year() <= 0 || from.Format(time.DateOnly) != period.From {
		return false
	}
	// 只有父段可以没有截止日。
	if period.Until == "" {
		return !finite
	}
	until, err := time.Parse(time.DateOnly, period.Until)
	// 截止日同样严格，并且必须晚于起点。
	return err == nil && until.Year() > 0 && until.Format(time.DateOnly) == period.Until && from.Before(until)
}

// validSecondmentCredentials 核对两侧非空核准事实和不同的实际占用凭据。
func validSecondmentCredentials(child, parent orgfacts.Assignment, sourceSeat string) bool {
	// 父段与接收段均须具备完整的已核准岗位和占用事实。
	for _, a := range []orgfacts.Assignment{child, parent} {
		if a.Position == "" || a.Quota == "" || a.Occupancy == "" || a.Worksite == "" || a.Evidence == "" {
			return false
		}
	}
	return sourceSeat != "" && sourceSeat == parent.Occupancy && child.Occupancy != parent.Occupancy
}

// sameSecondmentTerms 核对共用份额及工资组、发薪方和币种。
func sameSecondmentTerms(child, parent orgfacts.Assignment) bool {
	return child.Share != "" && child.Share == parent.Share && child.PayGroup != "" &&
		child.PayGroup == parent.PayGroup && child.Payor != "" && child.Payor == parent.Payor &&
		child.Currency != "" && child.Currency == parent.Currency && sameSecondmentFTE(child.FTE, parent.FTE)
}

// sameSecondmentFTE 复用定点校验并以有理数精确比较核准数量。
func sameSecondmentFTE(child, parent string) bool {
	childText, err := per.Quantity(child)
	if err != nil {
		return false
	}
	parentText, err := per.Quantity(parent)
	if err != nil {
		return false
	}
	// 有理数比较允许等值的不同十进制表示，且不经过浮点转换。
	childValue, childOK := new(big.Rat).SetString(childText)
	parentValue, parentOK := new(big.Rat).SetString(parentText)
	return childOK && parentOK && childValue.Cmp(parentValue) == 0
}

// validSecondmentIdentity 核对两段种类、独立段号和同一实际关系。
func validSecondmentIdentity(child, parent orgfacts.Assignment) bool {
	if child.Kind != "SECONDMENT" || (parent.Kind != "PRIMARY" && parent.Kind != "PART_TIME") {
		return false
	}
	return sameSecondmentParty(child, parent) && child.OrgID > 0 && parent.OrgID > 0 &&
		child.OrgID != parent.OrgID && child.Segment != "" && child.Segment != parent.Segment
}

// sameSecondmentParty 核对非空企业、自然人、雇佣及雇主。
func sameSecondmentParty(child, parent orgfacts.Assignment) bool {
	return child.TenantID > 0 && child.TenantID == parent.TenantID && child.Person != "" &&
		child.Person == parent.Person && child.Employment != "" && child.Employment == parent.Employment &&
		child.Employer != "" && child.Employer == parent.Employer
}
