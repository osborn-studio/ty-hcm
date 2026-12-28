// 保护停用后只可凭同一入口、代次和独立复核恢复原有用途。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PausedEntry 旧入口停留在停用前一代，授权或换绑推进代次后不得沿用停用证明。
func (k EntryExpiry) PausedEntry(ctx context.Context, tx *ent.Tx, subject string) (*ent.HcmPerEntryAccess, error) {
	u, err := tx.User.Query().Where(user.ID(k.User), user.TenantID(k.Tenant), user.StatusEQ(user.StatusDisabled), user.DeletedAtIsNil()).Only(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.HcmAccountEpoch.Query().Where(e.ID(int64(u.ID)), e.Version(k.Epoch+1)).ForUpdate().Only(ctx); err != nil {
		return nil, err
	}
	// 单据与专号绑定在原代次，停用期间不生成可读新入口。
	row, err := tx.HcmPerEntryAccess.Query().Where(a.ID(k.Access), a.UserID(int64(u.ID)), a.Epoch(k.Epoch), a.TenantID(int64(k.Tenant)),
		a.Version(k.Version), a.Dedicated(true), a.StateIn("PENDING", "WRITABLE")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	if err = k.exclusive(ctx, tx, row, subject); err != nil {
		return nil, err
	}
	owner := EntryOwner{User: k.User, Member: uint32(row.MemberID)}
	return row, owner.activeMember(ctx, tx, k.Tenant, k.At)
}

// ResumeEntry 已激活账号只恢复入口，未激活的仍须另领新票，均不恢复原来的授权。
func (k EntryExpiry) ResumeEntry(ctx context.Context, tx *ent.Tx, subject string) error {
	row, err := k.PausedEntry(ctx, tx, subject)
	if err != nil {
		return err
	}
	if row.State == "PENDING" {
		err = k.resumePending(ctx, tx)
	} else {
		_, err = accountwrite.Apply(ctx, tx, accountwrite.Input{Action: "ENABLE", TenantID: k.Tenant, UserID: k.User, MembershipID: uint32(row.MemberID), ExpectedVersion: k.Epoch + 1, At: k.At})
	}
	if err != nil {
		return err
	}
	return tx.HcmPerEntryAccess.UpdateOne(row).Where(a.Version(k.Version), a.Epoch(k.Epoch)).SetEpoch(k.Epoch + 2).AddVersion(1).Exec(ctx)
}

// resumePending 不触碰密码或激活凭据，只有后续当面重发后才能设密。
func (k EntryExpiry) resumePending(ctx context.Context, tx *ent.Tx) error {
	err := tx.User.UpdateOneID(k.User).Where(user.StatusEQ(user.StatusDisabled)).SetStatus(user.StatusPending).Exec(ctx)
	if err != nil {
		return err
	}
	return tx.HcmAccountEpoch.UpdateOneID(int64(k.User)).Where(e.Version(k.Epoch + 1)).SetInvalidatedAt(k.At).AddVersion(1).Exec(ctx)
}

// OwnershipReason 限本次已核权的办理事务读取同一原单和命令的说明，查阅留痕失败不交付。
func (repo SecretRepo) OwnershipReason(ctx context.Context, tx *ent.Tx, u SecretUse, q SecretRead) (string, error) {
	if repo.Keys == nil || q.Binding <= 0 || q.User <= 0 || q.Ref.ID <= 0 {
		return "", roles.ErrForbidden
	}
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(u.Tenant), s.CaseID(u.Case), s.CommandID(u.Command), s.Item("REASON"), s.ID(q.Ref.ID), s.PurgedAtIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return "", err
	}
	use, err := tx.HcmPerRetention.Query().Where(r.TenantID(u.Tenant), r.BookID(u.Book), r.SecretID(row.ID), r.CaseID(u.Case), r.ScopeKey(u.Scope), r.State("OPEN")).ForUpdate().Only(ctx)
	if err != nil || !usable(use) {
		return "", roles.ErrForbidden
	}
	// 用绑定的真实载体和用户记录本次授权，外层事务成功后才能返回。
	plain, err := repo.Keys.verify(row)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	q.Book, q.Ref, q.Purpose = u.Book, reference(row), "DETAIL"
	d := delivery{request: q, row: row, scope: sumText([]byte(u.Scope))}
	if err = d.grant(ctx, tx); err != nil {
		return "", err
	}
	return string(plain), nil
}
