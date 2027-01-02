// 详情按实际待遇引用读取工资金额，查阅与原事务一起提交。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PageSalary 绑定工作、人员、密文和查看身份。
type PageSalary struct {
	DailyDocumentRead                // 已授权工作
	Pay               *ent.HcmPerPay // 本工作有效待遇
}

// SalaryKept 只核实这份金额仍在用。不解密，不给任何数字，也不算一次查看。
func (r SecretRepo) SalaryKept(ctx context.Context, tx *ent.Tx, q PageSalary) error {
	_, err := r.salaryRow(ctx, tx, q)
	return err
}

// salaryRow 原始金额和调薪后的金额均按工作正式版定位。
func (r SecretRepo) salaryRow(ctx context.Context, tx *ent.Tx, q PageSalary) (*ent.HcmPerSecret, error) {
	j, p := q.Job, q.Pay
	if j == nil || p == nil || r.Keys == nil || p.EmploymentID != j.ID || p.TenantID != int64(r.Session.TenantID) || j.TenantID != p.TenantID || q.Binding <= 0 || !digestCode.MatchString(q.Scope) {
		return nil, roles.ErrForbidden
	}
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(j.TenantID), s.PersonID(j.PersonID), s.ID(p.AmountID), s.Item("SALARY"), s.PurgedAtIsNil(), s.EraseState("OPEN"), s.EraseEpoch(0)).ForShare().Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// DailySalary 写下查看记录后才交出完整金额。
func (r SecretRepo) DailySalary(ctx context.Context, tx *ent.Tx, q PageSalary) (string, error) {
	row, err := r.salaryRow(ctx, tx, q)
	if err != nil {
		return "", err
	}
	// 金额查阅仅登记引用，不在日志中记录值。
	d := delivery{row: row, scope: q.Scope, request: SecretRead{Ref: reference(row), Book: r.Session.BookID, User: int64(r.Session.UserID), Binding: q.Binding, Purpose: "DETAIL"}}
	return r.showSalary(ctx, tx, d)
}

// showSalary 解密和留痕全部成功才可交付。
func (r SecretRepo) showSalary(ctx context.Context, tx *ent.Tx, d delivery) (string, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return "", errSecretFault
	}
	body, err := r.Keys.verify(d.row)
	defer clear(body)
	if err != nil || !per.ValidSalaryAmount(string(body)) {
		return "", roles.ErrConflict
	}
	if d.grant(ctx, tx) != nil || perlog.Record(ctx, "OK", nil) != nil {
		return "", errSecretFault
	}
	return string(body), nil
}
