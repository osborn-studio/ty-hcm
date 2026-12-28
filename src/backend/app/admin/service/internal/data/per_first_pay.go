// 入职和名单启用在建立工作后写首版待遇。核准安排、工资组合和任职同一事务提交。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FirstPay 只供持企业与人员锁的命令使用。金额取本次已核准安排，不从执行请求读取。
type FirstPay struct {
	Use        SecretUse // 该人员的工资计期用途
	Employment int64     // 刚建立的雇佣
	Policy     int64     // 已核准工资组合主键
	Group      string    // 工资组
	Currency   string    // 币种
	Unit       string    // 计薪单位
	Amount     string    `json:"-"` // 本次批准的十进制原文
	Proof      string    // 首段生效凭据
	Since      time.Time // 补缺待遇的实际起日，零值取工作起始日
}

// FirstPayResult 供原事件登记三条业务变更，不含工资金额原文。
type FirstPayResult struct {
	Pay      *ent.HcmPerPay  // 首版待遇
	Basis    *ent.HcmPerTerm // 关联首版待遇主键
	Relation *ent.HcmPerTerm // 原用工关系
}

// Install 仅为新工作建立首版，重放由原指令回读，错误必须由业务事务回滚。
func (a FirstPay) Install(ctx context.Context, tx *ent.Tx, repo SecretRepo) (*FirstPayResult, error) {
	if tx == nil || repo.Keys == nil || a.Employment <= 0 || a.Use.Person <= 0 || a.Proof == "" || a.Policy <= 0 {
		return nil, roles.ErrInvalid
	}
	if _, err := per.EntryAmount(a.Amount); err != nil {
		return nil, err
	}
	job, err := a.lockJob(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 新入职按工作起始日，在册补缺从启用日起，不补造此前待遇。
	a.Since = a.payFrom(job)
	if err = a.checkGroup(ctx, tx, job); err != nil {
		return nil, err
	}
	ref, err := a.writeSalary(ctx, tx, repo)
	if err != nil {
		return nil, err
	}
	return a.persist(ctx, tx, job, ref.ID)
}

// writeSalary 密封本次核准金额并按独立用途登记，不产生额外查询。
func (a FirstPay) writeSalary(ctx context.Context, tx *ent.Tx, repo SecretRepo) (SecretRef, error) {
	// 原文只在本次密封调用期间短暂保留，返回前清除。
	amount := []byte(a.Amount)
	defer clear(amount)
	return repo.Write(ctx, tx, SecretWrite{Use: a.Use, Item: "SALARY", Plain: amount})
}

// payFrom 缺失待遇的起点不早于原工作起日，也不追溯本次启用之前。
func (a FirstPay) payFrom(job *ent.HcmPerEmployment) time.Time {
	if a.Since.After(job.ValidFrom) {
		return a.Since
	}
	return job.ValidFrom
}

// lockJob 同一雇佣的待遇不能从第二次首版写入覆盖。
func (a FirstPay) lockJob(ctx context.Context, tx *ent.Tx) (*ent.HcmPerEmployment, error) {
	u := a.Use
	job, err := tx.HcmPerEmployment.Query().Where(j.TenantID(u.Tenant), j.OriginBookID(u.Book), j.PersonID(u.Person), j.ID(a.Employment), j.EmployerKey(u.Company)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	exists, err := tx.HcmPerPay.Query().Where(p.TenantID(u.Tenant), p.EmploymentID(job.ID)).Exist(ctx)
	if err == nil && exists {
		return nil, roles.ErrConflict
	}
	return job, err
}

// checkGroup 重新按实际门店、起日和雇主读两份核准原件。长期工作不允许跨越有限批准。
func (a FirstPay) checkGroup(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment) error {
	seg, err := tx.HcmPerSegment.Query().Where(s.TenantID(job.TenantID), s.EmploymentID(job.ID), s.Kind("PRIMARY"), s.RevisionID(job.RevisionID),
		s.ValidFromLTE(a.Since), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(a.Since)), s.ReplacedByIsNil(), s.PayGroup(a.Group), s.Currency(a.Currency)).ForShare().Only(ctx)
	if err != nil {
		return err
	}
	q := perstore.Lookup{Tenant: job.TenantID, Book: job.OriginBookID, Store: fmt.Sprint(seg.OrgID), Day: a.Since}
	f, err := q.Duty(ctx, tx.Client(), perstore.DutyRequest{Company: job.EmployerKey, Group: a.Group})
	if err != nil {
		return err
	}
	// 主岗按同一政策生效，不能从同名组合中另借单位或发薪人。
	if f.Payroll.ID != a.Policy || f.Currency != a.Currency || f.Unit != a.Unit || f.Payor != seg.PayorKey {
		return roles.ErrConflict
	}
	for _, row := range []*ent.HcmPerPolicy{f.Payroll, f.Duty} {
		if row.ValidUntil != nil && (job.ValidUntil == nil || job.ValidUntil.After(*row.ValidUntil)) {
			return roles.ErrConflict
		}
	}
	return nil
}

// persist 期间轴只指向真实待遇版号，和原关系采用同一雇佣生效日。
func (a FirstPay) persist(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, amount int64) (*FirstPayResult, error) {
	pay, err := tx.HcmPerPay.Create().SetTenantID(job.TenantID).SetOriginBookID(job.OriginBookID).SetRevisionID(job.RevisionID).SetEmploymentID(job.ID).
		SetPayGroup(a.Group).SetCurrency(a.Currency).SetUnitKey(a.Unit).SetPolicyID(a.Policy).SetAmountID(amount).
		SetValidFrom(a.Since).SetNillableValidUntil(job.ValidUntil).Save(ctx)
	if err != nil {
		return nil, err
	}
	// 两条属性都保留原始业务修订，便于日后独立切段。
	axis := func(kind, value string) *ent.HcmPerTermCreate {
		return tx.HcmPerTerm.Create().SetTenantID(job.TenantID).SetOriginBookID(job.OriginBookID).SetRevisionID(job.RevisionID).SetEmploymentID(job.ID).
			SetAxis(kind).SetValueKey(value).SetProofRef(a.Proof).SetValidFrom(a.Since).SetNillableValidUntil(job.ValidUntil)
	}
	rows, err := tx.HcmPerTerm.CreateBulk(axis("PAY_BASIS", fmt.Sprint(pay.ID)), axis("RELATION", job.RelationKind)).Save(ctx)
	if err != nil {
		return nil, err
	}
	return &FirstPayResult{Pay: pay, Basis: rows[0], Relation: rows[1]}, nil
}
