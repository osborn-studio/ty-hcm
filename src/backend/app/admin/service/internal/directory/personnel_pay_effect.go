// 调薪只投影批准日前后两个版本，不产生实发工资，不写入审批或编制。
package directory

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PayRevision 服务端按批准原件核实金额引用，投影只携带独立的版本和依据。
type PayRevision struct {
	Change         PayAmendment // 本次批准的组合
	Previous, Next PayRate      // 锁内原待遇和核准新待遇
	Basis          PayAxis      // 与新待遇同一修订的工作轴
	Review         SalaryReview // 有新金额时重验双方
}

// authorize 同组调薪、换组及跨公司均先核资格，不对无权者返回冲突详情。
func (a PayAmendment) authorize(g MoveGuard, r SalaryReview) (PayDifference, error) {
	if g.Ref.Kind != a.Kind {
		return PayDifference{}, roles.ErrInvalid
	}
	d, err := a.Difference()
	if err != nil || !d.NewAmount {
		return d, err
	}
	if r.Subject != g.Ref.Subject || int64(r.Final.TenantID) != g.Ref.Tenant {
		return PayDifference{}, roles.ErrForbidden
	}
	// 续办与首次执行都必须重核原人资格。
	if err = r.Check(g.stage()); err != nil {
		return PayDifference{}, err
	}
	return d, nil
}

// matches 不能复用其他单号、日期或待遇，新金额须另起受控引用。
func (r PayRevision) matches(ref MoveRef, d PayDifference) bool {
	old, next := r.Previous, r.Next
	if old.ID <= 0 || old.Revision <= 0 {
		return false
	}
	if old.Terms != r.Change.Before || next.Terms != r.Change.After || old.ID == next.ID || next.ID <= 0 || next.Revision != ref.Revision {
		return false
	}
	if old.AmountID <= 0 || next.AmountID <= 0 || (old.AmountID != next.AmountID) != d.NewAmount {
		return false
	}
	// 排他终点衔接原待遇版本，不得覆写下一次已生效的待遇。
	_, span, err := per.SplitTransfer(payrollPeriod(old.Period), ref.Day)
	if err != nil || payrollPartWindow(span) != next.Period {
		return false
	}
	return r.matchesBasis(ref)
}

// matchesBasis 核准待遇行和工作待遇轴须属于同一修订及同一业务期间。
func (r PayRevision) matchesBasis(ref MoveRef) bool {
	b, next := r.Basis, r.Next
	return b.valid() && b.Name == "PAY_BASIS" && b.Revision == ref.Revision && b.Value == payrollID(next.ID) && b.Period == next.Period
}

// checkPay 先验批准版本，再核对变更前的主岗与冲突。
func (p PayrollMonth) checkPay(g MoveGuard, r PayRevision) error {
	if err := g.ready(); err != nil {
		return err
	}
	d, err := r.Change.authorize(g, r.Review)
	if err != nil {
		return err
	}
	ref := g.Ref
	if ref.Kind == "TRANSFER" || ref.Job != p.Job || ref.Tenant != p.Tenant || !r.matches(ref, d) {
		return roles.ErrConflict
	}
	// 换组时必须从原工作主岗接续，单调薪则随同一工作取当日实际主岗。
	if ref.Kind != "PAY" && !slices.ContainsFunc(p.Posts, func(v PayPost) bool {
		return v.Kind == "PRIMARY" && v.Number == ref.Segment && v.Period.Until == ref.Day && v.Terms == r.Previous.Terms
	}) {
		return roles.ErrConflict
	}
	return g.conflicts(d, r.Next.Period.Until)
}

// ChangePay 在原月投影副本上试切。换岗时传同日已核准的候选岗位，跨公司另建工作。
func (p PayrollMonth) ChangePay(g MoveGuard, r PayRevision) (PayrollMonth, error) {
	if err := p.checkPay(g, r); err != nil {
		return PayrollMonth{}, err
	}
	// 以核算预检复核原、新工资组合及主岗覆盖。
	if !p.splitPay(r) {
		return PayrollMonth{}, roles.ErrConflict
	}
	rows, err := p.Preview()
	if err != nil {
		return PayrollMonth{}, err
	}
	if !paidOnChange(rows, g.Ref, r) {
		return PayrollMonth{}, roles.ErrConflict
	}
	return p, nil
}

// splitPay 只切待遇和 PAY_BASIS，旧段和支援的派出来源原样保留。
func (p *PayrollMonth) splitPay(r PayRevision) bool {
	price := slices.Index(p.Rates, r.Previous)
	axis := slices.IndexFunc(p.Axes, func(a PayAxis) bool {
		return a.Name == "PAY_BASIS" && a.Value == payrollID(r.Previous.ID) && a.Period == r.Previous.Period && a.valid()
	})
	if price < 0 || axis < 0 {
		return false
	}
	// 新引用不得覆盖任何既有记录。
	if slices.ContainsFunc(p.Rates, func(a PayRate) bool { return a.ID == r.Next.ID }) ||
		slices.ContainsFunc(p.Axes, func(a PayAxis) bool { return a.ID == r.Basis.ID }) {
		return false
	}
	p.Rates = append(slices.Clone(p.Rates), r.Next)
	p.Axes = append(slices.Clone(p.Axes), r.Basis)
	p.Rates[price].Period.Until = r.Next.Period.From
	p.Axes[axis].Period.Until = r.Next.Period.From
	return true
}

// paidOnChange 仅本月生效日唯一主岗能承接该版本，不以调薪改动任职。
func paidOnChange(rows []PaySlice, ref MoveRef, r PayRevision) bool {
	found := false
	for _, row := range rows {
		if !row.CountPay || row.Period.From > ref.Day || row.Period.Until <= ref.Day {
			continue
		}
		if found || row.PayID != r.Next.ID {
			return false
		}
		found = true
	}
	return found
}
