// 工号的永久归属、公司主号和工作用途各自留存，不因转店或离职消失。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
)

// recordUses 本次新标识仅用于这份工作，不能把其他域的同号误认为本人。
func (x *entryChanges) recordUses(emp int64, ids []*ent.HcmPerIdentifier) error {
	if x.staffOwner == 0 {
		return nil
	}
	r := x.rows
	for _, v := range ids {
		if v.Kind == "STAFF" && v.Namespace == r.Company && v.ValueKey == r.StaffNo && v.ValidFrom.Equal(r.Day) {
			return x.useNumber(emp, v.ID)
		}
	}
	return ErrConflict
}

// useNumber 返聘时公司主号仍存在，无需重复登记。
func (x *entryChanges) useNumber(emp, id int64) error {
	r := x.rows
	main, err := x.Tx.HcmPerStaffUse.Query().Where(u.TenantID(r.Tenant), u.CompanyKey(r.Company), u.PersonID(r.PersonID), u.Role("COMPANY"),
		u.ReplacedByIsNil(), u.Or(u.ValidUntilIsNil(), u.ValidUntilGT(r.Day))).ForShare().Only(x.ctx)
	rows := []*ent.HcmPerStaffUseCreate{x.staffUse("WORK").SetIdentifierID(id).SetEmploymentID(emp).SetNillableValidUntil(r.Until)}
	// 公司主号建立后不能因新增一份工作而改写原号主。
	switch {
	case ent.IsNotFound(err):
		rows = append(rows, x.staffUse("COMPANY"))
	case err != nil:
		return err
	case main.OwnerID != x.staffOwner || main.ValidFrom.After(r.Day) || main.ValidUntil != nil:
		return ErrConflict
	}
	// 公司主号和工作主号一并写入，审计采用实际持久化编号。
	saved, err := x.Tx.HcmPerStaffUse.CreateBulk(rows...).Save(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range saved {
		x.add("STAFF_USE", v.ID, v.Version)
	}
	return nil
}

// staffUse 公司主号不挂在某次入职或离职上，保留真实来源修订。
func (x *entryChanges) staffUse(role string) *ent.HcmPerStaffUseCreate {
	r := x.rows
	return x.Tx.HcmPerStaffUse.Create().SetTenantID(r.Tenant).SetOriginBookID(r.Book).SetCompanyKey(r.Company).SetRole(role).
		SetPersonID(r.PersonID).SetOwnerID(x.staffOwner).SetRevisionID(r.Revision).SetValidFrom(r.Day)
}

// closeStaffUse 仅截止本次离开的工作主号，历史尚未切换的标识没有独立工作用途。
func (x *transferChange) closeStaffUse(log *changeBatch) error {
	j := x.job
	// 固定期限的工作主号与原雇佣同止。锁定和截止都必须核对同一上界。
	end := originalEnd(j.ValidUntil, u.ValidUntilIsNil, u.ValidUntil)
	r, err := x.Tx.HcmPerStaffUse.Query().Where(u.TenantID(j.TenantID), u.EmploymentID(j.ID), u.ReplacedByIsNil(), u.Role("WORK"), end).ForUpdate().Only(x.ctx)
	if ent.IsNotFound(err) && x.owners == nil {
		return nil
	}
	if err != nil {
		return termLookupError(err)
	}
	if r.PersonID != j.PersonID || r.CompanyKey != j.EmployerKey || r.IdentifierID == nil || *r.IdentifierID != x.exit.Staff.ID || !r.ValidFrom.Equal(j.ValidFrom) {
		return ErrConflict
	}
	log.closeRow("STAFF_USE", r.ID, r.Version)
	return x.Tx.HcmPerStaffUse.UpdateOne(r).Where(u.Version(r.Version), end).SetValidUntil(x.q.Day).AddVersion(1).SetUpdatedAt(x.Now).Exec(x.ctx)
}
