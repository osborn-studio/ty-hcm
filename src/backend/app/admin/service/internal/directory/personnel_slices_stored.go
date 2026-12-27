// 新版预检先还原同一工作的有效轴、政策和金额引用。组织、成本及原段依据仍需独立核准，不回填缺列。
package directory

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	pay "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	policy "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	segment "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	term "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// monthSources 当前获权工作的核算月，始终复用一个事务的视图。
type monthSources struct {
	PayrollMonth                               // 已逐段核过账套、责任、成本和字段权
	ctx          context.Context               // 原事务上下文
	db           *ent.Client                   // 锁内主库
	work         *workNumbers                  // 工作主号的完整映射
	span         perroll.Window                // 当地自然月
	terms        []*ent.HcmPerTerm             // 逐轴真实来源
	rates        []*ent.HcmPerPay              // 当月可能命中的金额版
	main         map[int64]*ent.HcmPerSegment  // 本月主岗
	policies     map[int64]perstore.PolicyRead // 每版核准依据
	proofs       map[int64]salaryRevision      // 实际生效凭据
}

// StoredAxes 只消费锁内已核的任职和责任范围，重新查询工作主号、状态、用工关系和待遇。
func (p PayrollMonth) StoredAxes(ctx context.Context, db *ent.Client) (PayrollMonth, error) {
	span, err := perroll.Month(p.Month, p.Zone)
	if err != nil {
		return PayrollMonth{}, err
	}
	index, err := loadWorkNumbers(ctx, db, p.Tenant, []int64{p.Job})
	if err != nil {
		return PayrollMonth{}, err
	}
	x := monthSources{PayrollMonth: p, ctx: ctx, db: db, work: index[p.Job], span: span}
	return x.checked()
}

// checked 先还原可信工作和待遇，再复用按月切片的无重叠、无空档检查。
func (x *monthSources) checked() (PayrollMonth, error) {
	if x.work.job.EmploymentNo != x.Employment || x.Book < 1 {
		return PayrollMonth{}, roles.ErrConflict
	}
	// 不允许外层传入的工作轴和工资版本影响真实预检。
	x.Axes, x.Rates = nil, nil
	for _, step := range []func() error{x.loadTerms, x.loadRates, x.loadPrimary, x.loadPolicies, x.loadProofs, x.assemble} {
		if err := step(); err != nil {
			return PayrollMonth{}, err
		}
	}
	if _, err := x.Preview(); err != nil {
		return PayrollMonth{}, err
	}
	return x.PayrollMonth, nil
}

// loadTerms 只读取三个受控工作轴，主号由 staff_use 独立提供。
func (x *monthSources) loadTerms() error {
	var err error
	x.terms, err = x.db.HcmPerTerm.Query().Where(term.TenantID(x.Tenant), term.EmploymentID(x.Job), term.ReplacedByIsNil(), term.AxisIn("STATUS", "RELATION", "PAY_BASIS"),
		term.ValidFromLT(payrollTime(x.span.Until)), term.Or(term.ValidUntilIsNil(), term.ValidUntilGT(payrollTime(x.span.From)))).
		Order(ent.Asc(term.FieldAxis, term.FieldValidFrom, term.FieldID)).All(x.ctx)
	return err
}

// loadRates 与工作分开查询，调薪不能产生新主岗、工号或份额。
func (x *monthSources) loadRates() error {
	var err error
	x.rates, err = x.db.HcmPerPay.Query().Where(pay.TenantID(x.Tenant), pay.EmploymentID(x.Job), pay.ReplacedByIsNil(), pay.ValidFromLT(payrollTime(x.span.Until)),
		pay.Or(pay.ValidUntilIsNil(), pay.ValidUntilGT(payrollTime(x.span.From)))).Order(ent.Asc(pay.FieldValidFrom, pay.FieldID)).All(x.ctx)
	return err
}

// loadPrimary 取核准原岗的稳定门店而非名称，未覆盖的实际主岗不能遗漏。
func (x *monthSources) loadPrimary() error {
	rows, err := x.db.HcmPerSegment.Query().Where(segment.TenantID(x.Tenant), segment.EmploymentID(x.Job), segment.ReplacedByIsNil(), segment.Kind("PRIMARY"),
		segment.ValidFromLT(payrollTime(x.span.Until)), segment.Or(segment.ValidUntilIsNil(), segment.ValidUntilGT(payrollTime(x.span.From)))).All(x.ctx)
	if err != nil {
		return err
	}
	x.main = map[int64]*ent.HcmPerSegment{}
	for _, v := range rows {
		x.main[v.ID] = v
	}
	return x.verifyPrimary()
}

// verifyPrimary 逐一复核原段、原份额和期间，防止以一段顶替另一段。
func (x *monthSources) verifyPrimary() error {
	seen := map[int64]bool{}
	for _, post := range x.Posts {
		if post.Kind != "PRIMARY" || post.Period.From >= x.span.Until || post.Period.Until != "" && post.Period.Until <= x.span.From {
			continue
		}
		v := x.main[post.ID]
		if v == nil || seen[v.ID] || !post.matchesPrimary(v) {
			return roles.ErrConflict
		}
		seen[v.ID] = true
	}
	return rosterDependency(len(seen) == len(x.main) && len(x.main) > 0)
}

// matchesPrimary 核算责任、工资组和实际份额不可被另一个投影覆盖。
func (p PayPost) matchesPrimary(v *ent.HcmPerSegment) bool {
	span := rosterSpan(v.ValidFrom, v.ValidUntil)
	return p.Job == v.EmploymentID && p.Number == v.SegmentNo && p.Share == v.ShareKey && payrollQuantity(p.FTE) == payrollQuantity(v.Fte) &&
		p.Period.From == span.From && p.Period.Until == span.Until && p.Terms.Group == v.PayGroup && p.Terms.Payor == v.PayorKey && p.Terms.Currency == v.Currency
}

// loadPolicies 按已选工资版原号回读，不扩大到无关企业或更换成最新政策。
func (x *monthSources) loadPolicies() error {
	var ids []int64
	for _, v := range x.rates {
		ids = append(ids, v.PolicyID)
	}
	if len(ids) == 0 {
		return perstore.ErrPayrollMissing
	}
	rows, err := x.db.HcmPerPolicy.Query().Where(policy.TenantID(x.Tenant), policy.IDIn(payrollUnique(ids)...)).
		Select(policy.FieldID, policy.FieldKind, policy.FieldPolicyKey, policy.FieldRevisionNo, policy.FieldDigest).All(x.ctx)
	if err != nil {
		return err
	}
	// 这里只从工资版取原号，组合和适用范围还要按每个门店复核。
	x.policies = map[int64]perstore.PolicyRead{}
	for _, r := range rows {
		x.policies[r.ID] = perstore.PolicyRead{ID: r.ID, Kind: r.Kind, Key: r.PolicyKey, Revision: r.RevisionNo, Digest: r.Digest}
	}
	return nil
}

// assemble 重算实际工作期后先还原工作主号，其余各轴独立核批准版与变更日。
func (x *monthSources) assemble() error {
	span := rosterSpan(x.work.job.ValidFrom, x.work.job.ValidUntil)
	x.Period = perroll.Window{From: span.From, Until: span.Until}
	x.Axes = slices.Clone(x.work.main)
	for _, v := range x.terms {
		if err := x.addTerm(v); err != nil {
			return err
		}
	}
	return x.addRates()
}
