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

// openingFillPay 只给确实缺工资的既有工作补第一版待遇。
func (x *openingSession) openingFillPay(plan perstore.OpeningPlan, in openingInstall) error {
	if len(plan.Pay) == 0 {
		return nil
	}
	jobs, err := x.Tx.HcmPerEmployment.Query().Where(e.TenantID(x.lookup.Tenant), e.PersonID(in.person)).All(x.ctx)
	if err != nil {
		return err
	}
	// 逐份缺待遇工作在当前公司名单行内复算并补首版。
	for work, ref := range plan.Pay {
		if err := x.fillPlanPay(jobs, work, ref, in); err != nil {
			return err
		}
	}
	return nil
}

// fillPlanPay 按原工作和公司行定位后交首版待遇写入。
func (x *openingSession) fillPlanPay(jobs []*ent.HcmPerEmployment, work int64, ref string, in openingInstall) error {
	job := openingJob(jobs, work)
	if job == nil {
		return roles.ErrConflict
	}
	part := x.partForCompany(job.EmployerKey)
	if part == nil {
		return roles.ErrConflict
	}
	return part.fillExistingPay(job, ref, in)
}

// openingJob 在已锁同人工作中定位待补待遇的一份。
func openingJob(jobs []*ent.HcmPerEmployment, work int64) *ent.HcmPerEmployment {
	for _, job := range jobs {
		if job.ID == work {
			return job
		}
	}
	return nil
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

// fillExistingPay 先复算待遇引用再建立首版，已有待遇由 FirstPay 拒绝覆盖。
func (y *openingSession) fillExistingPay(job *ent.HcmPerEmployment, ref string, in openingInstall) error {
	if job.OriginBookID != y.lookup.Book || job.EmployerKey != y.post.EmployerKey {
		return roles.ErrConflict
	}
	cur, err := y.payRef()
	if err != nil || cur != ref {
		return roles.ErrConflict
	}
	u := data.SecretUse{Tenant: y.lookup.Tenant, Book: y.lookup.Book, Command: y.command.ID, Case: y.rev.CaseID,
		Person: job.PersonID, Company: job.EmployerKey, Subject: y.frozen.Subject, Scope: fmt.Sprintf("pay:%d", job.ID)}
	pay := data.FirstPay{Use: u, Employment: job.ID, Policy: y.duty.Payroll.ID, Group: y.row.Values["工资组"],
		Currency: y.duty.Currency, Unit: y.duty.Unit, Amount: y.row.Values["工资金额"], Proof: in.proof}
	_, err = pay.Install(y.ctx, y.Tx, y.vault)
	return err
}
