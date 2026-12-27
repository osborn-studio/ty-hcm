// 合并或反向拆分只替代公司主号用途，工作主号、实发号和永久号主保持原样。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
)

// companyNumbers 按本修订批准结果重建公司主号。只有原合并替代的记录可用于还原。
func (z *recordCheck) companyNumbers(log *changeBatch) error {
	current, prior := z.existingNumbers()
	if len(current) == 0 {
		return ErrConflict
	}
	// 当前公司主号在同一事务中关旧开新，任何一项失败则保留全部旧关系。
	next, err := z.nextCompanies(current, prior)
	if err != nil {
		return err
	}
	if err = z.retireCompanies(log, current); err != nil {
		return err
	}
	return z.adoptCompanies(log, next)
}

// existingNumbers 只收录仍可用于返聘的公司主号及本次可逆转的原版。
func (z *recordCheck) existingNumbers() ([]*ent.HcmPerStaffUse, []*ent.HcmPerStaffUse) {
	var current, prior []*ent.HcmPerStaffUse
	for _, r := range z.facts.Uses {
		if r.Role != "COMPANY" || r.ValidUntil != nil {
			continue
		}
		if r.ReplacedBy == nil {
			current = append(current, r)
		}
		if len(z.prior) > 0 && valueOf(r.ReplacedBy) == z.prior[0].RevisionID {
			prior = append(prior, r)
		}
	}
	return current, prior
}

// nextCompanies 拆回后各人恢复各自公司主号，合并时只保留已确认的首选。
func (z *recordCheck) nextCompanies(current, prior []*ent.HcmPerStaffUse) ([]*ent.HcmPerStaffUseCreate, error) {
	var next []*ent.HcmPerStaffUseCreate
	if z.check.Kind == "SPLIT" {
		if len(prior) == 0 {
			return nil, ErrConflict
		}
		for _, r := range prior {
			next = append(next, z.companyNumber(r, r.PersonID))
		}
		return next, nil
	}
	return z.mergeCompanies(current)
}

// mergeCompanies 只有原公司本人的已核主号有资格被选中。
func (z *recordCheck) mergeCompanies(current []*ent.HcmPerStaffUse) ([]*ent.HcmPerStaffUseCreate, error) {
	var next []*ent.HcmPerStaffUseCreate
	seen := map[string]bool{}
	for _, r := range current {
		if z.plan.CompanyOwners[r.CompanyKey] == r.OwnerID && !seen[r.CompanyKey] {
			seen[r.CompanyKey] = true
			next = append(next, z.companyNumber(r, z.to.ID))
		}
	}
	if len(next) != len(z.plan.CompanyOwners) {
		return nil, ErrConflict
	}
	return next, nil
}

// companyNumber 公司、原号主和可用起日均取自已锁原版，签发账套由本次核准修订确定。
func (z *recordCheck) companyNumber(r *ent.HcmPerStaffUse, person int64) *ent.HcmPerStaffUseCreate {
	return z.Tx.HcmPerStaffUse.Create().SetTenantID(z.q.Tenant).SetOriginBookID(z.q.Book).SetRevisionID(z.row.ID).
		SetRole("COMPANY").SetValidFrom(r.ValidFrom).SetCompanyKey(r.CompanyKey).SetPersonID(person).SetOwnerID(r.OwnerID)
}

// retireCompanies 人员和逐条用途均已锁住，再比对受影响行总数。
func (z *recordCheck) retireCompanies(log *changeBatch, rows []*ent.HcmPerStaffUse) error {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if len(z.prior) > 0 && r.RevisionID != z.prior[0].RevisionID {
			return ErrConflict
		}
		ids = append(ids, r.ID)
		log.closeRow("STAFF_USE", r.ID, r.Version)
	}
	n, err := z.Tx.HcmPerStaffUse.Update().Where(u.TenantID(z.q.Tenant), u.IDIn(ids...), u.Role("COMPANY"), u.ReplacedByIsNil()).
		SetReplacedBy(z.row.ID).AddVersion(1).SetUpdatedAt(z.Now).Save(z.ctx)
	if err == nil && n != len(rows) {
		return ErrConflict
	}
	return err
}

// adoptCompanies 落账版本与同单审计一一对应。
func (z *recordCheck) adoptCompanies(log *changeBatch, rows []*ent.HcmPerStaffUseCreate) error {
	saved, err := z.Tx.HcmPerStaffUse.CreateBulk(rows...).Save(z.ctx)
	if err != nil {
		return err
	}
	for _, r := range saved {
		log.add("STAFF_USE", r.ID, r.Version)
	}
	return nil
}
