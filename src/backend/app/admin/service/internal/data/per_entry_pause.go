// 暂停只收回当前唯一专号的访问，不提前结束本人绑定或改动原单。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PauseEntry 持有原单双方账号和企业锁后，核实专号未承担其他工作或办理。
func (k EntryExpiry) PauseEntry(ctx context.Context, tx *ent.Tx, subject string) error {
	_, r, err := k.lock(ctx, tx)
	if err != nil {
		return err
	}
	if !r.Dedicated || r.State != "PENDING" && r.State != "WRITABLE" {
		return roles.ErrConflict
	}
	if err = k.exclusive(ctx, tx, r, subject); err != nil {
		return err
	}
	return k.pauseAccount(ctx, tx, r)
}

// pauseAccount 禁止把其他原因停用的账号认作本次保护停用。
func (k EntryExpiry) pauseAccount(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) error {
	status := user.StatusNormal
	if r.State == "PENDING" {
		status = user.StatusPending
	}
	ok, err := tx.User.Query().Where(user.ID(k.User), user.TenantID(k.Tenant), user.StatusEQ(status), user.DeletedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrConflict
	}
	return k.disable(ctx, tx, uint32(r.MemberID))
}

// exclusive 入口、实际绑定和工作须属于同一组，避免误停其他工作账号。
func (k EntryExpiry) exclusive(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess, subject string) error {
	other, err := tx.HcmPerEntryAccess.Query().Where(a.UserID(r.UserID), a.IDNEQ(r.ID), a.StateNEQ("INVALID")).Exist(ctx)
	if err != nil {
		return err
	}
	if other {
		return roles.ErrConflict
	}
	// 归并到在职人员的入口不属于本次停用范围。
	active, err := (entryEmployment{tenant: r.TenantID, key: subject, at: k.At}).employed(ctx, tx)
	if err != nil {
		return err
	}
	if active {
		return roles.ErrConflict
	}
	_, err = (EntryTransfer{Previous: k, PreviousSubject: subject}).previousBinding(ctx, tx, r)
	return err
}
