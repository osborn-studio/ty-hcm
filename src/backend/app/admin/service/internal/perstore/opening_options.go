// 启用预检一次读取授权门店所有公司的双签启用日与工资组合。
package perstore

import (
	"context"
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
)

// OpeningOptions 用原核准规则限定每家公司在启用日的组合。
type OpeningOptions struct {
	Day    time.Time             // 核准启用日
	Policy int64                 // 启用版本
	Groups map[string]*DutyFacts // 已配对的工资组
}

// OpeningOptions 查询数不随文件中的人数和公司数增加。
func (q Lookup) OpeningOptions(ctx context.Context, db *ent.Client, units []int64) (map[int64]map[string]OpeningOptions, error) {
	rows, err := db.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind("APPROVAL"), p.State("CONFIRMED"), p.ValidFromLTE(q.Day)).Order(p.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	// 同一审批人绑定只加载一次。
	signers, err := policySigners(ctx, db, rows)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[string]OpeningOptions{}
	for _, unit := range units {
		q.Store = strconv.FormatInt(unit, 10)
		out[unit] = q.storeOptions(rows, payBatch{unit: unit, signers: signers})
	}
	return out, nil
}

// storeOptions 仅在内存按门店与公司配对。
func (q Lookup) storeOptions(rows []*ent.HcmPerPolicy, b payBatch) map[string]OpeningOptions {
	options := q.openingDays(rows, b)
	for company, v := range options {
		b.company = company
		v.Groups = q.openingPay(v.Day, rows, b)
		options[company] = v
	}
	return options
}

// openingDays 一份启用日期可以写明多家门店。没写到这家门店，或者这家门店有两份有效的，都不采用。
func (q Lookup) openingDays(rows []*ent.HcmPerPolicy, b payBatch) map[string]OpeningOptions {
	out := map[string]OpeningOptions{}
	seen := map[string]bool{}
	for _, row := range rows {
		s, err := parseApproval(row.Spec)
		if err != nil || s.enable == nil || s.enable.Employer != s.Company || !slices.Contains(s.Books, q.Book) || !slices.Contains(s.Units, b.unit) || !b.usable(row, q.Day) {
			continue
		}
		// 一家公司只允许一份生效依据。
		day, err := time.Parse(time.DateOnly, s.enable.From)
		if err != nil || day.After(q.Day) || seen[s.Company] {
			delete(out, s.Company)
		} else {
			out[s.Company] = OpeningOptions{Day: day, Policy: row.ID}
		}
		seen[s.Company] = true
	}
	return out
}

// openingPay 用同一工资组合和核算责任原件配对。
func (q Lookup) openingPay(day time.Time, rows []*ent.HcmPerPolicy, b payBatch) map[string]*DutyFacts {
	q.Day = day
	var current []*ent.HcmPerPolicy
	for _, r := range rows {
		if !r.ValidFrom.After(day) && (r.ValidUntil == nil || r.ValidUntil.After(day)) {
			current = append(current, r)
		}
	}
	out := map[string]*DutyFacts{}
	for _, group := range q.groupPolicies(b, current) {
		if v := q.pairedDuty(group); v != nil {
			out[v.PayGroup] = v
		}
	}
	return out
}

// pairedDuty 计薪与责任必须恰好各一份。
func (q Lookup) pairedDuty(group []*ent.HcmPerPolicy) *DutyFacts {
	if len(group) != 2 {
		return nil
	}
	a, c := group[0], group[1]
	spec, _ := parseApproval(a.Spec)
	if spec.pay != nil {
		a, c = c, a
	}
	v, err := q.dutyFacts(a, c)
	if err != nil {
		return nil
	}
	return v
}
