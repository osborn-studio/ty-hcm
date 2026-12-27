// 已核准归属或取消的人员命令先取公共锁，原撤单流程已经持锁时可复用内部仓储。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Cancel 仅在原单取消权限已经核实的同一人员命令中执行，不能从入口号跨单。
func (o EntryOperator) Cancel(ctx context.Context, tx *ent.Tx, revision int64, k EntryExpiry) error {
	set := entrySubjects{operator: o, revision: revision}
	if err := set.lock(ctx, tx); err != nil {
		return err
	}
	if err := set.checkAccess(ctx, tx, k); err != nil {
		return err
	}
	return CancelEntry(ctx, tx, k)
}

// Transfer 在同一原单事务锁定误开号及核准原账号，重算双方在职状态。
func (o EntryOperator) Transfer(ctx context.Context, tx *ent.Tx, revision int64, k EntryTransfer) error {
	if !k.valid() {
		return roles.ErrInvalid
	}
	set := entrySubjects{operator: o, revision: revision, owner: k.Original.Owner}
	if err := set.lock(ctx, tx); err != nil {
		return err
	}
	if err := set.checkAccess(ctx, tx, k.Previous); err != nil {
		return err
	}
	if err := k.workStatus(ctx, tx); err != nil {
		return err
	}
	return TransferEntry(ctx, tx, k)
}

// checkAccess 实际企业、账套、原单、修订和账号必须同时指向本次入口。
func (s entrySubjects) checkAccess(ctx context.Context, tx *ent.Tx, k EntryExpiry) error {
	t := s.locked
	if t.Tenant != int64(k.Tenant) || !s.operator.At.Equal(k.At) {
		return roles.ErrForbidden
	}
	ok, err := tx.HcmPerDocket.Query().Where(d.TenantID(t.Tenant), d.BookID(t.Book), d.CaseID(t.Case), d.RevisionID(s.revision), d.Kind("ENTRY")).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrConflict
	}
	ok, err = tx.HcmPerEntryAccess.Query().Where(e.ID(k.Access), e.TenantID(t.Tenant), e.BookID(t.Book), e.CaseID(t.Case), e.UserID(int64(k.User)), e.StateNEQ("INVALID")).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrConflict
	}
	return err
}

// workStatus 误开主体已经在职时必须先核归属，不能直接撤权。原账号不继承传入的在职标志。
func (k *EntryTransfer) workStatus(ctx context.Context, tx *ent.Tx) error {
	a := k.Original
	employment := entryEmployment{tenant: int64(a.Tenant), key: k.PreviousSubject, at: a.At}
	active, err := employment.employed(ctx, tx)
	if err != nil {
		return err
	}
	if active {
		return roles.ErrConflict
	}
	employment.key = a.Subject
	owner := *a.Owner
	owner.Employed, err = employment.employed(ctx, tx)
	k.Original.Owner = &owner
	return err
}
