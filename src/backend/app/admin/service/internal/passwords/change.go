// 本人用旧密码改新密码。
package passwords

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// Change 一次本人改密码。旧密码已经核对过，这里在锁内确认核对之后没有变过。
type Change struct {
	Proof identity.Proof // 旧密码的核对结果。
	Hash  string         // 新密码的散列。
}

// Change 换成新密码并结束全部登录，包括当前设备。两台设备同时改时，后到的一方按登录失效处理。
func (s *Store) Change(ctx context.Context, in Change) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	return roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error {
		if _, err := roles.LockAccount(ctx, tx, in.Proof.UserID()); err != nil {
			return err
		}
		h, err := s.auth.Recheck(ctx, tx, in.Proof)
		if err != nil {
			return err
		}
		return s.replace(ctx, tx, h, in.Hash)
	}).Err
}

// replace 写新散列、升代并留记录。没用过的重置凭据一起作废。
func (s *Store) replace(ctx context.Context, tx *ent.Tx, h identity.Holder, hash string) error {
	at, err := databaseTime(ctx, tx, h.TenantID)
	if err != nil {
		return err
	}
	// 口令记录按本人的登录名找。
	a := account{tenant: h.TenantID, user: h.UserID, name: h.Username}
	row, err := a.credential(tx.UserCredential.Query()).Only(ctx)
	if err != nil {
		return err
	}
	err = tx.UserCredential.UpdateOne(row).SetCredential(hash).ClearResetTokenHash().ClearResetTokenExpiresAt().Exec(ctx)
	if err != nil {
		return err
	}
	if err = a.endLogins(ctx, tx, at); err != nil {
		return err
	}
	// 办理人写改之前的代次。
	return write(ctx, tx, entry{action: ActionChange, tenant: h.TenantID, who: Actor{UserID: h.UserID, MemberID: h.MemberID, Epoch: h.Epoch},
		detail: detail{UserID: h.UserID}})
}
