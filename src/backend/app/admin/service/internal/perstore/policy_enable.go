// 启用日期每家公司一个。一份规则可以写明多家门店，同一家门店同一天只能有一份。
package perstore

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// checkEnable 别的规则键已经给同一家门店登记过、期间又重叠时，核对不通过。门店不重叠的照常登记。
func (x *policyDesk) checkEnable(s policySpec) error {
	query := x.tx.HcmPerPolicy.Query().Where(p.TenantID(x.Tenant), p.Kind("APPROVAL"), p.State("CONFIRMED"), p.PolicyKeyNEQ(x.key.key),
		p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(x.next.ValidFrom)))
	if x.next.ValidUntil != nil {
		query.Where(p.ValidFromLT(*x.next.ValidUntil))
	}
	rows, err := query.Order(p.ByID()).All(x.ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(rows, s.sameOpening) {
		return roles.ErrConflict
	}
	return nil
}

// sameOpening 判断另一份规则是不是同一家公司、同一账套、同一门店的启用日期。读不懂的旧规则不算。
func (s policySpec) sameOpening(row *ent.HcmPerPolicy) bool {
	old, err := parseApproval(row.Spec)
	if err != nil || old.enable == nil || old.Company != s.Company {
		return false
	}
	shared := func(a, b []int64) bool {
		return slices.ContainsFunc(a, func(id int64) bool { return slices.Contains(b, id) })
	}
	return shared(old.Books, s.Books) && shared(old.Units, s.Units)
}
