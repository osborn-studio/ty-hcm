// 新公司启用时为原有共用现值登记本工作独立的使用期间。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	work "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ShareOpening 只接受本次修订刚写入的工作，既有公司不重复登记用途。
func (q ProfileWorkQuery) ShareOpening(ctx context.Context, tx *ent.Tx, rev int64, count int) error {
	jobs, err := tx.HcmPerEmployment.Query().Where(work.TenantID(q.Tenant), work.PersonID(q.Person), work.RevisionID(rev)).All(ctx)
	if err != nil {
		return err
	}
	if len(jobs) != count || count < 1 {
		return roles.ErrConflict
	}
	// 主体与资料按同一时点核实，尚缺的字段由后续补缺路径采用。
	rows, err := q.currentProfiles(ctx, tx)
	if err != nil {
		return err
	}
	subject, err := profileSubject(ctx, tx, q.Tenant, q.Person)
	if err != nil {
		return err
	}
	bulk, err := q.openingUses(tx, subject, jobs, rows)
	if err != nil || len(bulk) == 0 {
		return err
	}
	return tx.HcmPerRetention.CreateBulk(bulk...).Exec(ctx)
}

// openingUses 复用正常入职的用途编号、实际办理时点及原密件引用。
func (q ProfileWorkQuery) openingUses(tx *ent.Tx, subject string, jobs []*ent.HcmPerEmployment, rows []*ent.HcmPerProfile) ([]*ent.HcmPerRetentionCreate, error) {
	var bulk []*ent.HcmPerRetentionCreate
	for _, r := range rows {
		if len(sharedKeys(r.FieldCode)) == 0 {
			continue
		}
		if r.SecretID == nil || *r.SecretID <= 0 || r.Edition <= 0 {
			return nil, roles.ErrConflict
		}
		plan := ProfileAdoption{Tenant: q.Tenant, Person: q.Person, Secret: *r.SecretID, Field: r.FieldCode}
		// 每家公司只关联自己的工作，不能复用其他账套的用途。
		for _, job := range jobs {
			// 业务日决定资料版本，实际创建工作的时刻决定用途起点，不能早于资料启用。
			plan.At = job.CreatedAt
			if r.ActiveFrom.After(plan.At) {
				plan.At = r.ActiveFrom
			}
			use := ProfileUse{Book: job.OriginBookID, Company: job.EmployerKey, Work: job.ID, Until: job.ValidUntil}
			bulk = append(bulk, plan.profileUse(tx, r.ID, use).SetSubjectKey(subject))
		}
	}
	return bulk, nil
}
