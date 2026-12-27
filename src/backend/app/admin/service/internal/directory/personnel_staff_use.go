// 工号的永久归属、公司主号和工作用途各自留存，不因转店或离职消失。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersliceproof"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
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
	if r.PersonID != j.PersonID || r.CompanyKey != j.EmployerKey || r.IdentifierID == nil || *r.IdentifierID != x.exit.Staff.ID {
		return ErrConflict
	}
	// 多段相接的主号只截止实际受影响的末段，其他历史段保持原期间。
	if err := x.joinedUse(r); err != nil {
		return err
	}
	log.closeRow("STAFF_USE", r.ID, r.Version)
	return x.endUse(log, r, end)
}

// joinedUse 主号版本须自工作首日按日相接，空档、重复和尚未生效的段都不放行。
func (x *transferChange) joinedUse(tail *ent.HcmPerStaffUse) error {
	rows, err := x.Tx.HcmPerStaffUse.Query().Where(u.TenantID(x.job.TenantID), u.EmploymentID(x.job.ID),
		u.ReplacedByIsNil(), u.Role("WORK")).Order(ent.Asc(u.FieldValidFrom)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	// 逐段核对衔接，末段即离职实际截止的一段。
	from := x.job.ValidFrom
	for _, r := range rows {
		if !r.ValidFrom.Equal(from) {
			return ErrConflict
		}
		if r.ID == tail.ID {
			return x.usableTail(r)
		}
		if r.ValidUntil == nil {
			return ErrConflict
		}
		from = *r.ValidUntil
	}
	return ErrConflict
}

// usableTail 末段必须在离职日之前已生效，否则没有任何期间可截止。
func (x *transferChange) usableTail(r *ent.HcmPerStaffUse) error {
	if !r.ValidFrom.Before(x.q.Day) {
		return ErrConflict
	}
	return nil
}

// endUse 无签发引用时原地缩短；已被签发片引用的原行和原期间原样退出当前版本。
func (x *transferChange) endUse(log *changeBatch, r *ent.HcmPerStaffUse, end predicate.HcmPerStaffUse) error {
	signed, err := signedScope{Tx: x.Tx, Ctx: x.ctx, Tenant: x.q.Tenant}.frozen(r.ID, x.q.Day, hcmpersliceproof.UseID)
	if err != nil {
		return err
	}
	if signed {
		return x.renewUse(log, r)
	}
	return x.Tx.HcmPerStaffUse.UpdateOne(r).Where(u.Version(r.Version), end).SetValidUntil(x.q.Day).AddVersion(1).SetUpdatedAt(x.Now).Exec(x.ctx)
}

// renewUse 原行保留原期间并由本次修订替代，另立截止本次日期的当前有效片。
func (x *transferChange) renewUse(log *changeBatch, r *ent.HcmPerStaffUse) error {
	err := x.Tx.HcmPerStaffUse.UpdateOne(r).Where(u.Version(r.Version), u.ReplacedByIsNil()).
		SetReplacedBy(x.row.ID).SetUpdatedAt(x.Now).AddVersion(1).Exec(x.ctx)
	if err != nil {
		return err
	}
	// 新片沿用原起始、公司主号和工号，只把真实截止日落在当前版本上。
	next, err := x.Tx.HcmPerStaffUse.Create().SetTenantID(r.TenantID).SetOriginBookID(x.q.Book).SetRevisionID(x.row.ID).
		SetCompanyKey(r.CompanyKey).SetPersonID(r.PersonID).SetEmploymentID(*r.EmploymentID).SetOwnerID(r.OwnerID).
		SetNillableIdentifierID(r.IdentifierID).SetRole(r.Role).SetValidFrom(r.ValidFrom).SetValidUntil(x.q.Day).Save(x.ctx)
	if err != nil {
		return err
	}
	log.add("STAFF_USE", next.ID, 1)
	return nil
}
