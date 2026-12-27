// 独立调薪只切待遇和待遇引用。任何阶段均从实际工作、工资组合与当前授权复核。
package directory

import (
	"fmt"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// moveSalary 仅保存前段和核实过的密文引用。
type moveSalary struct {
	Old  *ent.HcmPerPay      // 待接续的原待遇
	Pair perstore.SalaryPair // 由当次原单及前段确定的金额
}

// salaryMove 不改变旧交接单和普通异动授权。
func (t *approvalTicket) salaryMove() bool { return t.directMove() && t.body.Term.Axis == "PAY_BASIS" }

// salaryFields 原经办同一授权可读并填写工资，终审必须持独立批准资格。
func salaryFields(q *policy.Request) {
	q.Fields["history.salary"] = "read"
	if q.Action == "entry" {
		q.Action, q.Fields["salary"], q.Fields["term"] = "pay_change", "write", "write"
		return
	}
	q.Action, q.Fields["salary"] = "pay_approve", "read"
}

// salaryWriter 新金额的写用途不能替代读用途，不能用不同对象或身份的两份许可拼接。
func salaryWriter(q policy.Request, grants []policy.Grant) bool {
	for _, g := range grants {
		if slices.Contains(g.Fields["salary"], "read") && policy.Allows(q, []policy.Grant{g}) {
			return true
		}
	}
	return false
}

// sealMoveSalary 只把用途受限的资料引用写入原单。
func (t *approvalTicket) sealMoveSalary(job *ent.HcmPerEmployment, value string) error {
	id, err := perstore.SealSalary(t.ctx, t.Tx, job, value)
	if err != nil {
		return err
	}
	t.body.Term.Value = fmt.Sprintf("amount-%d", id)
	return nil
}

// freezeMove 变更内容包含旧待遇、实际组合政策及双方金额密文摘要。
func (v *termChange) freezeMove() error {
	if err := v.moveSubject(); err != nil {
		return err
	}
	if v.salaryMove() {
		if err := v.loadSalary(); err != nil {
			return err
		}
	}
	v.digest = orgDigest(v.subject, v.job, v.segment, v.previous, v.proof)
	if v.salary != nil {
		v.digest = orgDigest(v.digest, v.salary)
	}
	return nil
}

// loadSalary 旧引用、版本和实际工作不符则不允许用新金额掩盖原缺失。
func (v *termChange) loadSalary() error {
	if err := v.salaryAccess(); err != nil {
		return err
	}
	if v.previous == nil {
		return roles.ErrConflict
	}
	old, err := v.Tx.HcmPerPay.Query().Where(p.TenantID(v.q.Tenant), p.EmploymentID(v.job.ID), p.ReplacedByIsNil(), p.ValidUntilIsNil()).ForShare().Only(v.ctx)
	if err != nil {
		return termLookupError(err)
	}
	// 任职、待遇轴和正式版必须同源。
	if fmt.Sprint(old.ID) != v.previous.ValueKey || old.RevisionID != v.previous.RevisionID || !old.ValidFrom.Equal(v.previous.ValidFrom) || old.OriginBookID != v.q.Book {
		return roles.ErrConflict
	}
	if err = v.salaryCombination(old); err != nil {
		return err
	}
	return v.salaryAmounts(old)
}

// salaryAccess 当前公司和单店必须允许每一项工资读写。
func (v *termChange) salaryAccess() error {
	var fields perstore.FieldVersion
	if v.pool != nil {
		fields = v.pool.fields
	} else {
		versions, err := perstore.LoadFieldVersions(v.ctx, v.Tx.Client(), v.q.Tenant, []string{v.job.EmployerKey})
		if err != nil {
			return err
		}
		fields, _ = versions.Resolve(v.job.EmployerKey, v.segment.OrgID)
	}
	// 不能将普通异动权限或单独一项工资查看权拼成调薪。
	m := fields.Matrix
	if !m.Allows("arrange", "salary", true) || !m.Allows("arrange", "history.salary", false) || !m.Allows("approve", "salary", false) || !m.Allows("approve", "history.salary", false) {
		return roles.ErrForbidden
	}
	return nil
}

// salaryCombination 只改金额仍需重读核准组及原发薪主体。
func (v *termChange) salaryCombination(old *ent.HcmPerPay) error {
	keys, err := v.q.SalaryPolicy(v.ctx, v.Tx.Client(), old)
	if err != nil {
		return err
	}
	s := v.segment
	if keys[0] != v.job.EmployerKey || keys[1] != s.PayorKey || old.PayGroup != s.PayGroup || old.Currency != s.Currency {
		return roles.ErrConflict
	}
	v.proof.Owner = s.PayorKey
	return nil
}

// salaryAmounts 只对通过上下文验证的两份金额应用组合规则。
func (v *termChange) salaryAmounts(old *ent.HcmPerPay) error {
	id, err := per.RecordID(strings.TrimPrefix(v.proof.Value, "amount-"))
	if err != nil || v.proof.Value != fmt.Sprintf("amount-%d", id) {
		return roles.ErrConflict
	}
	s := &moveSalary{Old: old, Pair: perstore.SalaryPair{Before: old.AmountID, After: id}}
	before, after, err := s.Pair.Amounts(v.ctx, v.Tx, v.job)
	if err != nil {
		return err
	}
	// 同一金额不得通过再次申请虚增待遇版。
	if salaryDecimal(before) == salaryDecimal(after) {
		return roles.ErrInvalid
	}
	terms := PayTerms{Payor: v.segment.PayorKey, Group: old.PayGroup, Currency: old.Currency, Unit: old.UnitKey}
	if _, err = (PayAmendment{Kind: "PAY", Before: terms, After: terms, Amount: &after}).Difference(); err != nil {
		return err
	}
	v.salary = s
	return nil
}

// replaceSalary 在执行原事务中写入真实新版本，随后仅把该版行号写入待遇轴。
func (v *termChange) replaceSalary(log *changeBatch) error {
	old, q := v.salary.Old, v.q
	err := v.Tx.HcmPerPay.UpdateOne(old).Where(p.ValidUntilIsNil(), p.ReplacedByIsNil(), p.AmountID(old.AmountID), p.RevisionID(old.RevisionID)).SetValidUntil(q.Day).Exec(v.ctx)
	if err != nil {
		return err
	}
	log.add("PAY", old.ID, 2).SetBeforeRef(fmt.Sprintf("PAY:%d:1", old.ID))
	// 新段沿用政策、工资组和单位，不改在岗、支援和份额。
	r, err := v.Tx.HcmPerPay.Create().SetTenantID(q.Tenant).SetOriginBookID(q.Book).SetEmploymentID(v.job.ID).SetRevisionID(v.row.ID).
		SetPayGroup(old.PayGroup).SetUnitKey(old.UnitKey).SetCurrency(old.Currency).SetPolicyID(old.PolicyID).SetAmountID(v.salary.Pair.After).SetValidFrom(q.Day).Save(v.ctx)
	if err != nil {
		return err
	}
	log.add("PAY", r.ID, 1)
	v.proof.Value = fmt.Sprint(r.ID)
	return nil
}

// salaryDecimal 仅去掉小数部分尾零，保留整数位和十进制精度。
func salaryDecimal(value string) string {
	if !strings.Contains(value, ".") {
		return value
	}
	return strings.TrimRight(strings.TrimRight(value, "0"), ".")
}
