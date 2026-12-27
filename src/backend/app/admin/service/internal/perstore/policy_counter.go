// 编号规则只有在双人核准时才能建立或推进同企业的原计数器。
package perstore

import (
	"fmt"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	owner "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/roles"
)

// policyCounter 保存锁内核准的原计数器与发号起点，不能跨请求使用。
type policyCounter struct {
	row   *ent.HcmPerCounter // 首版不存在
	key   string             // 序列键
	value int64              // 交接水位
}

// prepareCounter 同时查键和前版引用，不能把不匹配的计数器当作新序列。
func (x *policyDesk) prepareCounter(s policySpec) (policyCounter, error) {
	if x.next.Kind != "NUMBER" {
		return policyCounter{}, nil
	}
	if !s.numberKey(x.Tenant) {
		return policyCounter{}, roles.ErrInvalid
	}
	// 序列号和原规则号分别反查，防止断链后重建。
	prior := int64(0)
	if x.prior != nil {
		prior = x.prior.ID
	}
	rows, err := x.tx.HcmPerCounter.Query().Where(c.TenantID(x.Tenant), c.Or(c.SeriesKey(s.Series), c.PolicyID(prior))).
		Order(ent.Asc(c.FieldID)).ForUpdate().All(x.ctx)
	if err != nil {
		return policyCounter{}, err
	}
	return x.counterPlan(s, prior, rows)
}

// counterPlan 一条规则只对应声明的序列，缺失、重名或另一条仍在使用均须核实。
func (x *policyDesk) counterPlan(s policySpec, prior int64, rows []*ent.HcmPerCounter) (policyCounter, error) {
	plan := policyCounter{key: s.Series, value: s.Start}
	if len(rows) > 1 || len(rows) == 1 && (rows[0].PolicyID != prior || rows[0].SeriesKey != s.Series) {
		return policyCounter{}, roles.ErrConflict
	}
	if len(rows) == 1 {
		plan.row = rows[0]
	}
	if x.prior != nil && plan.row == nil && x.prior.State != "LEGACY" {
		return policyCounter{}, roles.ErrConflict
	}
	err := plan.check(x, s)
	return plan, err
}

// numberKey 防止另一公司或另一企业占用原计数器。
func (s policySpec) numberKey(tenant int64) bool {
	if s.Subtype == "PERSON" {
		return s.Series == fmt.Sprintf("person-no-%d", tenant)
	}
	return s.Series == "staff-no-"+s.Company && len(s.Prefix) > 0 && len(s.Prefix) <= 59
}

// check 上调也必须容纳下一号码，且不能低于现存的所有同格式历史号。
func (cn *policyCounter) check(x *policyDesk, s policySpec) error {
	if cn.row != nil {
		if cn.value == 0 {
			cn.value = cn.row.NextValue
		}
		if cn.value < cn.row.NextValue {
			return roles.ErrConflict
		}
	}
	// 初版没有显式起始号时从首号开始，绝不越过未核实的存量。
	if cn.value == 0 {
		cn.value = 1
	}
	return cn.available(x, s)
}

// available 上限、格式和已有号码三者独立核对。
func (cn policyCounter) available(x *policyDesk, s policySpec) error {
	r := NumberRule{TenantID: x.Tenant, PolicyID: x.next.ID, Series: s.Series, Prefix: s.Prefix, Width: s.Width}
	if _, err := checkNumberRule(r); err != nil {
		return err
	}
	if _, err := formatNumber(r, cn.value); err != nil {
		return err
	}
	values, err := x.issued(s)
	if err != nil {
		return err
	}
	return s.above(values, cn.value)
}

// issued 企业内号查全部人员。公司工号包括永久号主及尚未归并的历史标识。
func (x *policyDesk) issued(s policySpec) ([]string, error) {
	if s.Subtype == "PERSON" {
		return x.tx.HcmPerPerson.Query().Where(person.TenantID(x.Tenant)).Select(person.FieldPersonNo).Strings(x.ctx)
	}
	a, err := x.tx.HcmPerStaffOwner.Query().Where(owner.TenantID(x.Tenant), owner.CompanyKey(s.Company)).
		Select(owner.FieldStaffNo).Strings(x.ctx)
	if err != nil {
		return nil, err
	}
	b, err := x.tx.HcmPerIdentifier.Query().Where(i.TenantID(x.Tenant), i.Namespace(s.Company), i.Kind("STAFF")).
		Select(i.FieldValueKey).Strings(x.ctx)
	return append(a, b...), err
}

// above 仅比较同前缀同位数的十进制历史号，超出整数范围也不能当作未占用。
func (s policySpec) above(values []string, next int64) error {
	for _, v := range values {
		digits, ok := strings.CutPrefix(v, s.Prefix)
		if !ok || len(digits) != s.Width || strings.Trim(digits, "0123456789") != "" {
			continue
		}
		number, err := strconv.ParseInt(digits, 10, 64)
		if err != nil || number >= next {
			return roles.ErrConflict
		}
	}
	return nil
}

// publish 插入或条件更新使用同一事务，不更换原序列键。
func (cn policyCounter) publish(x *policyDesk) error {
	if x.next.Kind != "NUMBER" {
		return nil
	}
	if cn.row == nil {
		return x.tx.HcmPerCounter.Create().SetTenantID(x.Tenant).SetSeriesKey(cn.key).SetNextValue(cn.value).SetPolicyID(x.next.ID).Exec(x.ctx)
	}
	return x.tx.HcmPerCounter.UpdateOne(cn.row).Where(c.TenantID(x.Tenant), c.PolicyID(cn.row.PolicyID), c.NextValue(cn.row.NextValue)).
		SetPolicyID(x.next.ID).SetNextValue(cn.value).Exec(x.ctx)
}
