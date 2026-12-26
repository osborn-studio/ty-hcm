// Package data 在调用方持有账号、企业和绑定锁后，按稳定主键锁定人事写入的实际依赖。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// LockPERDraft 先锁原单再锁其修订，预读的所有权和版本仅用作对照。
func LockPERDraft(ctx context.Context, tx *ent.Tx, row *ent.HcmRevision) (bool, error) {
	root, err := tx.HcmCase.Query().Where(c.TenantID(row.TenantID), c.BookID(row.BookID), c.ID(row.CaseID),
		c.BusinessCode("PER")).ForUpdate().Only(ctx)
	// 指针变化不能逆序补取其他原单。
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil || root.CurrentNo != row.RevisionNo || row.SubjectKey == nil {
		return false, err
	}
	// 同一版本还应具有相同原人、门店和状态。
	_, err = tx.HcmRevision.Query().Where(r.TenantID(row.TenantID), r.BookID(row.BookID), r.ID(row.ID),
		r.CaseID(root.ID), r.RevisionNo(root.CurrentNo), r.SubjectKey(*row.SubjectKey), r.Version(row.Version),
		r.OwnerMemberID(row.OwnerMemberID), r.OwnerBindingID(row.OwnerBindingID), r.ApprovalState(row.ApprovalState)).ForUpdate().OnlyID(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// LockPERPerson 同企业根和直接别名一次按主键升序取锁，不跟随已变化的合并目标。
func LockPERPerson(ctx context.Context, tx *ent.Tx, row *ent.HcmPerPerson) (bool, error) {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(row.TenantID), p.Or(p.ID(row.ID), p.CanonicalID(row.ID))).
		Order(ent.Asc(p.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return false, err
	}
	// 只有仍是同一已核实的在用根才允许写入。
	for _, locked := range rows {
		if locked.ID == row.ID {
			return locked.CanonicalID == nil && locked.State == "ACTIVE" && locked.PersonKey == row.PersonKey && locked.Version == row.Version, nil
		}
	}
	return false, nil
}
