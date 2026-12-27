// 0065 从已核准的工资组合取单位、币种和发薪方，不从金额行或组名推断。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PayrollPolicy 当前工作已授权决策范围内的工资组合，保留原责任版与适用期间。
type PayrollPolicy struct {
	Book           int64  // 签发账套
	Company        string // 核准公司
	Group          string // 核算组
	Payor          string // 发薪方
	Unit           string // 工资单位
	Currency       string // 核准币种
	Zone           string // 业务时区
	Responsibility int64  // 责任版
	Digest         string // 组合原始摘要
	Until          string // 首个失效日
}

// ReadPayrollPolicy 按本片当日、真实主店、原号与原版本交给 0011 核验。旧资料需先独立核准才能进入新版。
func ReadPayrollPolicy(ctx context.Context, db *ent.Client, q Lookup, ref PolicyRead) (PayrollPolicy, error) {
	if ref.Kind != "APPROVAL" || ref.ID < 1 || ref.Revision < 1 || ref.Digest == "" {
		return PayrollPolicy{}, roles.ErrForbidden
	}
	row, err := q.PolicyAt(ctx, db, ref)
	if err != nil {
		return PayrollPolicy{}, err
	}
	spec, err := parsePolicy(row.Kind, row.Spec)
	if err != nil || row.State != "CONFIRMED" || row.VoidedAt != nil || spec.pay == nil {
		return PayrollPolicy{}, roles.ErrForbidden
	}
	// 强制从核准子类取所有字段，拒绝拿普通责任、模板或同名组替代。
	a := spec.pay
	out := PayrollPolicy{Book: q.Book, Company: a.Company, Group: a.Group, Payor: a.Payor, Unit: a.Unit, Currency: a.Currency, Zone: a.Zone, Responsibility: a.Responsibility, Digest: row.Digest}
	if row.ValidUntil != nil {
		out.Until = row.ValidUntil.Format(time.DateOnly)
	}
	return out, nil
}
