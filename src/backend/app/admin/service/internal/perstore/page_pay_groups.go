// 页面工资组按同一门店当日的双签责任资料与工资组合批量配对。
package perstore

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// PayOptions 同一企业所有同键版本一起读，避免先过滤范围掩盖重复核准。
func (q Lookup) PayOptions(ctx context.Context, db *ent.Client, company string) ([]*DutyFacts, error) {
	rows, err := db.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind("APPROVAL"), p.StateIn("CONFIRMED", "LEGACY"),
		p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day))).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 共用同一门店、雇主和主账范围，签署人整批读取。
	people, err := policySigners(ctx, db, rows)
	if err != nil {
		return nil, err
	}
	unit, err := strconv.ParseInt(q.Store, 10, 64)
	if err != nil {
		return nil, err
	}
	batch := payBatch{company: company, unit: unit, signers: people}
	return q.payPairs(policyContext{ctx, db, q.Tenant, q.Book}, batch, rows)
}

// policySigners 保留原核准时的账号及绑定。
func policySigners(ctx context.Context, db *ent.Client, rows []*ent.HcmPerPolicy) (map[int64]*ent.HcmPersonBinding, error) {
	var ids []int64
	for _, r := range rows {
		if r.MakerBindingID != nil && r.CheckerBindingID != nil {
			ids = append(ids, *r.MakerBindingID, *r.CheckerBindingID)
		}
	}
	people, err := db.HcmPersonBinding.Query().Where(binding.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 按原绑定定位，不读现任账号。
	out := map[int64]*ent.HcmPersonBinding{}
	for _, v := range people {
		out[v.ID] = v
	}
	return out, nil
}

// payBatch 同一批次已核账套和门店。
type payBatch struct {
	company string                          // 雇主
	unit    int64                           // 门店
	signers map[int64]*ent.HcmPersonBinding // 双签依据
}

// usable 与单条查询共用择期、摘要及自然人独立性校验。
func (b payBatch) usable(row *ent.HcmPerPolicy, day time.Time) bool {
	if row.State != "CONFIRMED" || row.MakerBindingID == nil || row.CheckerBindingID == nil || row.DecisionAt == nil {
		return false
	}
	m, c := b.signers[*row.MakerBindingID], b.signers[*row.CheckerBindingID]
	if m == nil || c == nil || m.UserID == c.UserID {
		return false
	}
	// 旧读不能用于新发单。
	v := storedVersion(row)
	v.maker, v.checker = m.PersonKey, c.PersonKey
	sel := policySelection{scope: v.scope, day: day.Format(time.DateOnly), newWrite: true}
	_, err := sel.selectVersion([]policyVersion{v})
	return err == nil
}

// payPairs 相同组命中多份原件时不能默选一份。
func (q Lookup) payPairs(check policyContext, b payBatch, rows []*ent.HcmPerPolicy) ([]*DutyFacts, error) {
	sets := q.groupPolicies(b, rows)
	var out []*DutyFacts
	for _, group := range sets {
		// 采用与在职名单相同的核准组合。
		if v := q.pairedDuty(group); v != nil {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, c *DutyFacts) int { return strings.Compare(a.PayGroup, c.PayGroup) })
	return q.checkedGroups(check, out)
}

// checkedGroups 同一门店所有选项必须与该主账时区一致，一次复核适用范围。
func (q Lookup) checkedGroups(check policyContext, rows []*DutyFacts) ([]*DutyFacts, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	spec, err := parseApproval(rows[0].Duty.Spec)
	if err != nil {
		return nil, err
	}
	if err = check.scope(spec.policyArea, q.Day); err != nil {
		return nil, err
	}
	// 核算组合也必须在本账套同一业务时区。
	return slices.DeleteFunc(rows, func(v *DutyFacts) bool {
		p, _ := parseApproval(v.Payroll.Spec)
		return v.Zone != spec.Zone || p.Zone != spec.Zone
	}), nil
}

// groupPolicies 同键冲突的原件均不能使用。
func (q Lookup) groupPolicies(b payBatch, rows []*ent.HcmPerPolicy) map[string][]*ent.HcmPerPolicy {
	counts, out := map[string]int{}, map[string][]*ent.HcmPerPolicy{}
	for _, r := range rows {
		counts[r.PolicyKey]++
	}
	// 只对当前核算范围内的原件分组。
	for _, r := range rows {
		s, err := parseApproval(r.Spec)
		if err != nil || s.Company != b.company || !slices.Equal(s.Books, []int64{q.Book}) || !s.coversPay(b.unit) {
			continue
		}
		if counts[r.PolicyKey] != 1 || !b.usable(r, q.Day) {
			continue
		}
		// 按岗位与计薪原件各自的工资组归类。
		if s.duty != nil {
			out[s.duty.Group] = append(out[s.duty.Group], r)
		}
		if s.pay != nil {
			out[s.pay.Group] = append(out[s.pay.Group], r)
		}
	}
	return out
}

// coversPay 工资组合可以写明多家门店，调店后原工资才继续适用。其余原件仍只认单独这一家门店。
func (s policySpec) coversPay(unit int64) bool {
	if s.pay != nil {
		return slices.Contains(s.Units, unit)
	}
	return slices.Equal(s.Units, []int64{unit})
}
