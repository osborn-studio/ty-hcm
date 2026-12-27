// 在册补缺只补缺失待遇和资料，既有工作、卡证和号主保持不变。
package directory

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// openingUses 从锁内完整在职重算资料采用范围，不取自文件行。
func (x *openingSession) openingUses(person int64) ([]data.ProfileUse, error) {
	rows, err := data.LockProfileWorks(x.ctx, x.Tx, data.ProfileWorkQuery{Tenant: x.lookup.Tenant, Person: person, At: x.Now})
	if err != nil {
		return nil, err
	}
	out := make([]data.ProfileUse, 0, len(rows))
	for _, v := range rows {
		out = append(out, data.ProfileUse{Book: v.Book, Company: v.Company, Work: v.Work, Until: v.Until})
	}
	return out, nil
}

// openingFillPay 只给确实缺工资的既有工作补第一版待遇，查询与写入分批完成。
func (x *openingSession) openingFillPay(plan perstore.OpeningPlan, in openingInstall) error {
	if len(plan.Pay) == 0 {
		return nil
	}
	jobs, err := x.Tx.HcmPerEmployment.Query().Where(e.TenantID(x.lookup.Tenant), e.PersonID(in.person)).Order(ent.Asc(e.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	items, err := x.openingPayList(plan.Pay, jobs, in)
	if err != nil {
		return err
	}
	// 批量准备后再一次写入，避免逐份缺薪工作重复查询政策与主岗。
	_, err = data.FirstPayList(items).Install(x.ctx, x.Tx, x.vault)
	return err
}

// openingPayList 在内存中按公司行生成缺薪计划，不逐份访问数据库。
func (x *openingSession) openingPayList(pays map[int64]string, jobs []*ent.HcmPerEmployment, in openingInstall) ([]data.FirstPay, error) {
	items := make([]data.FirstPay, 0, len(pays))
	for _, job := range jobs {
		// 只处理计划列明的缺薪工作。
		ref, ok := pays[job.ID]
		if !ok {
			continue
		}
		// 缺薪计划只从同公司原名单行取政策与金额。
		part := x.partForCompany(job.EmployerKey)
		if part == nil {
			return nil, roles.ErrConflict
		}
		item, err := part.fillExistingPay(job, ref, in)
		if err != nil {
			return nil, err
		}
		// 保留原工作顺序交给批量写入。
		items = append(items, item)
	}
	if len(items) != len(pays) {
		return nil, roles.ErrConflict
	}
	return items, nil
}

// partForCompany 一份待遇只能取自同公司的原名单行。
func (x *openingSession) partForCompany(company string) *openingSession {
	for _, y := range x.parts {
		if y.post != nil && y.post.EmployerKey == company {
			return y
		}
	}
	return nil
}

// fillExistingPay 先复算待遇引用再交首版待遇写入，已有待遇由批量核对拒绝覆盖。
func (y *openingSession) fillExistingPay(job *ent.HcmPerEmployment, ref string, in openingInstall) (data.FirstPay, error) {
	if job.OriginBookID != y.lookup.Book || job.EmployerKey != y.post.EmployerKey {
		return data.FirstPay{}, roles.ErrConflict
	}
	cur, err := y.payRef()
	if err != nil || cur != ref {
		return data.FirstPay{}, roles.ErrConflict
	}
	// 既有工作缺薪从启用日起补首版，不追溯原入职日。
	u := data.SecretUse{Tenant: y.lookup.Tenant, Book: y.lookup.Book, Command: y.command.ID, Case: y.rev.CaseID,
		Person: job.PersonID, Company: job.EmployerKey, Subject: y.frozen.Subject, Scope: fmt.Sprintf("pay:%d", job.ID)}
	return data.FirstPay{Use: u, Employment: job.ID, Policy: y.duty.Payroll.ID, Group: y.row.Values["工资组"],
		Currency: y.duty.Currency, Unit: y.duty.Unit, Amount: y.row.Values["工资金额"], Proof: in.proof, Since: y.rule.Day}, nil
}
