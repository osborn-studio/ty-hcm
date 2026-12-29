// 新办换岗和调入必须核实原待遇及目标工资组合，再与岗位同单接续。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// movePayroll 只存受控政策键和本单新金额引用，不通过通用回执发送。
type movePayroll struct {
	Group     string `json:",omitempty"` // 仅用工类型变更同时换组时指定
	Key       string // 接收工资组合
	NewAmount bool   // 新单位或币种必须核实调薪资格
	AmountID  int64  // 企业密封金额引用
}

// changesAmount 独立和同单调薪均需要实际审批人及原人核查。
func (t *approvalTicket) changesAmount() bool {
	return t.salaryMove() || t.body.Payroll != nil && t.body.Payroll.NewAmount
}

// transferSalary 新办时原待遇必须唯一，缺金额政策不代表可以跳过原待遇。
func (v *termChange) transferSalary() error {
	rows, err := v.Tx.HcmPerPay.Query().Where(p.TenantID(v.q.Tenant), p.EmploymentID(v.job.ID), p.ReplacedByIsNil(), p.ValidUntilIsNil()).ForShare().All(v.ctx)
	if err != nil {
		return err
	}
	// 切换前的兼容单没有待遇轴，不能把例外扩展给新建的异动。
	if len(rows) == 0 && v.legacyUnpaidTransfer() {
		return nil
	}
	if len(rows) != 1 {
		return roles.ErrConflict
	}
	return v.groupOrigin(rows[0])
}

// legacyUnpaidTransfer 旧受理只带来源引用，登记后按不可变的单据类别区分。
func (v *termChange) legacyUnpaidTransfer() bool {
	if v.source == nil || v.source.State != "LEGACY" || v.body.Payroll != nil {
		return false
	}
	// 新办在首次加载前即锁定雇佣号，后续始终按 MOVE 原单重验。
	if v.row == nil {
		return v.body.Term.Job == ""
	}
	return v.owners == nil || v.owners.docket.Kind == "TRANSFER"
}

// groupOrigin 用旧待遇轴逐一核对真实起始日和雇佣。
func (v *termChange) groupOrigin(old *ent.HcmPerPay) error {
	check := *v
	check.proof.Axis, check.proof.Value = "PAY_BASIS", ""
	// 沿用待遇只核对截至当日的完整链，允许当日已生效的独立调薪。
	if v.keepsPayBasis() && old.ValidFrom.Equal(v.q.Day) {
		check.proof.Day = v.q.Day.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	if err := check.lookupTerms(); err != nil {
		return err
	}
	if !check.matchesSalary(old) {
		return roles.ErrConflict
	}
	if err := check.salaryCombination(old); err != nil {
		return err
	}
	v.previous = check.previous
	return v.reviewGroup(old)
}

// matchesSalary 正式版和工资依据轴必须同源。
func (v *termChange) matchesSalary(old *ent.HcmPerPay) bool {
	r := v.previous
	return r != nil && fmt.Sprint(old.ID) == r.ValueKey && old.RevisionID == r.RevisionID && old.ValidFrom.Equal(r.ValidFrom) && old.OriginBookID == v.q.Book
}

// reviewGroup 原待遇核实后才允许暂缺核算责任资料。
func (v *termChange) reviewGroup(old *ent.HcmPerPay) error {
	// 只有初次暂存的缺配置草稿可留待送审核定目标。
	if v.row == nil && v.body.Selection != nil && v.body.Selection.Incomplete {
		return nil
	}
	return v.reviewTargetPay(old)
}

// reviewTargetPay 无变组要求时仅同公司、同发薪方和相同组合可保持原待遇。
func (v *termChange) reviewTargetPay(old *ent.HcmPerPay) error {
	d, in := v.proof.Target, v.body.Payroll
	if in == nil {
		return v.keepGroup(old)
	}
	next, err := v.q.TransferPayroll(v.ctx, v.Tx.Client(), d, in.Key)
	if err != nil {
		return err
	}
	// 引用旧金额时不把明文交给无金额权的经办或审批人。
	s := &moveSalary{Old: old, Next: next, Pair: perstore.SalaryPair{Before: old.AmountID, After: old.AmountID}}
	if err = v.groupDifference(s); err != nil {
		return err
	}
	if !in.NewAmount {
		if err = s.Pair.ReuseSalary(v.ctx, v.Tx, v.job); err != nil {
			return err
		}
	}
	v.salary = s
	v.digest = orgDigest(v.digest, v.previous, s, in)
	return nil
}

// keepGroup 跨公司和变组必须重新核准，新店也必须在原组合授权范围内。
func (v *termChange) keepGroup(old *ent.HcmPerPay) error {
	d := v.proof.Target
	if d.Company != v.proof.Company || d.PayGroup != old.PayGroup || d.Payor != v.segment.PayorKey || d.Currency != old.Currency {
		return roles.ErrConflict
	}
	if d.Store != v.proof.Store {
		q := v.q
		q.Store = d.Store
		if _, err := q.SalaryPolicy(v.ctx, v.Tx.Client(), old); err != nil {
			return err
		}
	}
	// 调店没有改金额的权限，只冻结两店共同覆盖的组合和政策。
	v.digest = orgDigest(v.digest, salaryTerms(old, d.Payor), old.PolicyID)
	return nil
}

// groupDifference 组合取自两份核准政策，金额要求由共享规则判定。
func (v *termChange) groupDifference(s *moveSalary) error {
	d, in := v.proof.Target, v.body.Payroll
	change := PayAmendment{Kind: "MOVE", Before: salaryTerms(s.Old, v.segment.PayorKey), After: salaryTerms(s.Next, d.Payor)}
	if in.NewAmount {
		if err := v.groupAccess(); err != nil {
			return err
		}
		s.Pair.After = in.AmountID
		_, after, err := s.Pair.Amounts(v.ctx, v.Tx, v.job)
		if err != nil {
			return err
		}
		change.Amount = &after
	}
	// 原工作同组合不能通过换岗申请额外一版工资。
	if d.Company == v.proof.Company && change.Before == change.After {
		return roles.ErrInvalid
	}
	_, err := change.Difference()
	return err
}

// salaryTerms 核准后的组合不含金额。
func salaryTerms(r *ent.HcmPerPay, payor string) PayTerms {
	return PayTerms{Payor: payor, Group: r.PayGroup, Unit: r.UnitKey, Currency: r.Currency}
}

// groupAccess 两侧门店均须满足相同的工资字段权限。
func (v *termChange) groupAccess() error {
	if err := v.salaryAccess(); err != nil {
		return err
	}
	d := v.proof.Target
	if v.proof.OtherSide() == nil {
		return nil
	}
	id, err := per.PlatformID(d.Store)
	if err != nil {
		return roles.ErrConflict
	}
	// 门店独立配置优先于公司版。
	versions, err := perstore.LoadFieldVersions(v.ctx, v.Tx.Client(), v.q.Tenant, []string{d.Company})
	if err != nil {
		return err
	}
	fields, ok := versions.Resolve(d.Company, int64(id))
	if !ok {
		return roles.ErrForbidden
	}
	return salaryMatrix(fields)
}

// writeGroup 使用刚刚写入的实际岗位反查调入雇佣，同公司保持原工作。
func (v *termChange) writeGroup(log *changeBatch, segment int64) error {
	if v.salary == nil {
		return nil
	}
	dst := *v
	dst.proof.Axis, dst.proof.Owner = "PAY_BASIS", v.proof.Target.Payor
	if v.transfer != nil && v.transfer.exit != nil {
		if err := dst.bindGroupJob(segment); err != nil {
			return err
		}
	}
	// 任一行写入失败则换岗与授权清退一起回滚。
	if err := dst.replaceSalary(log); err != nil {
		return err
	}
	if err := dst.replaceTerm(log); err != nil {
		return err
	}
	return dst.payHandoff(log)
}

// bindGroupJob 调出侧已整组关闭旧待遇轴，不重复收短。
func (v *termChange) bindGroupJob(segment int64) error {
	s, err := v.Tx.HcmPerSegment.Get(v.ctx, segment)
	if err != nil {
		return err
	}
	if s.TenantID != v.q.Tenant || s.RevisionID != v.row.ID || s.EmploymentID == v.job.ID {
		return ErrConflict
	}
	// 新雇佣必须属于同一人、同一租户及已核准的接收雇主。
	job, err := v.Tx.HcmPerEmployment.Get(v.ctx, s.EmploymentID)
	if err != nil {
		return err
	}
	if job.TenantID != v.q.Tenant || job.PersonID != v.job.PersonID || job.EmployerKey != v.proof.Target.Company {
		return ErrConflict
	}
	v.previous, v.job = nil, job
	return nil
}
