// 取消只留有限状态提示，满期后在账号锁内判断是否停用专号。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	entry "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// EntryExpiry 由持有原单及本人范围锁的调用方在真实工作集合上重算。
type EntryExpiry struct {
	Tenant  uint32    // 企业
	User    uint32    // 账号
	Epoch   int64     // 本次账号版本
	Access  int64     // 本单入口
	Version int64     // 入口版本
	Command int64     // 停用命令
	At      time.Time // 取消或回收时刻
}

// lock 账号与入口都必须匹配同一代次。
func (k EntryExpiry) lock(ctx context.Context, tx *ent.Tx) (*ent.HcmAccountEpoch, *ent.HcmPerEntryAccess, error) {
	if tx == nil || k.Tenant == 0 || k.User == 0 || k.Command <= 0 || k.Epoch <= 0 || k.Access <= 0 || k.Version <= 0 || k.At.IsZero() {
		return nil, nil, accountwrite.ErrInvalid
	}
	e, err := tx.HcmAccountEpoch.Query().Where(epoch.ID(int64(k.User)), epoch.Version(k.Epoch)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, nil, err
	}
	r, err := tx.HcmPerEntryAccess.Query().Where(entry.ID(k.Access), entry.Version(k.Version), entry.UserID(int64(k.User)),
		entry.TenantID(int64(k.Tenant)), entry.Epoch(k.Epoch)).ForUpdate().Only(ctx)
	return e, r, err
}

// CancelEntry 不接受重复取消重置期限。
func CancelEntry(ctx context.Context, tx *ent.Tx, k EntryExpiry) error {
	_, r, err := k.lock(ctx, tx)
	if err != nil {
		return err
	}
	if r.State != "WRITABLE" && r.State != "PENDING" && r.State != "READ_ONLY" {
		return accountwrite.ErrConflict
	}
	cancelled, err := tx.HcmPerEntryAccess.UpdateOne(r).Where(entry.Version(k.Version)).SetState("CANCELLED").
		SetExpiresAt(k.At.Add(30 * 24 * time.Hour)).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	return k.schedule(ctx, tx, cancelled)
}

// ExpireEntry 到期仅回收这张单，保留新单和其他工作。
func ExpireEntry(ctx context.Context, tx *ent.Tx, k EntryExpiry) error {
	e, r, err := k.lock(ctx, tx)
	if err != nil {
		return err
	}
	if r.State != "CANCELLED" || r.ExpiresAt == nil || k.At.Before(*r.ExpiresAt) {
		return accountwrite.ErrConflict
	}
	// 到期任务可能延迟，按执行时刻核实本人及别名下的工作。
	employed, err := (expiryJob{entry: r, at: k.At}).employed(ctx, tx)
	if err != nil {
		return err
	}
	err = tx.HcmPerEntryAccess.UpdateOne(r).Where(entry.Version(k.Version)).SetState("INVALID").AddVersion(1).Exec(ctx)
	if err != nil || !r.Dedicated || employed {
		return err
	}
	return k.stopUnused(ctx, tx, e, r)
}

// stopUnused 有同一代次其他入口时继续保留账号。
func (k EntryExpiry) stopUnused(ctx context.Context, tx *ent.Tx, e *ent.HcmAccountEpoch, r *ent.HcmPerEntryAccess) error {
	other, err := tx.HcmPerEntryAccess.Query().Where(entry.TenantID(r.TenantID), entry.UserID(r.UserID),
		entry.Epoch(r.Epoch), entry.StateNEQ("INVALID")).Exist(ctx)
	if err != nil || other {
		return err
	}
	return k.stop(ctx, tx, e, r)
}

// stop 已激活者用平台停用并撤权，待激活者直接收票禁登。
func (k EntryExpiry) stop(ctx context.Context, tx *ent.Tx, e *ent.HcmAccountEpoch, r *ent.HcmPerEntryAccess) error {
	var history []EntryStop
	if json.Unmarshal(e.StopSources, &history) != nil {
		return accountwrite.ErrConflict
	}
	history = append(history, EntryStop{Kind: "ENTRY_EXPIRED", Source: k.Command, Epoch: e.Version + 1, From: k.At})
	raw, err := json.Marshal(history)
	if err != nil {
		return err
	}
	// 按状态选择停用动作，历史与代次不可分开提交。
	if err = k.disable(ctx, tx, uint32(r.MemberID)); err != nil {
		return err
	}
	return tx.HcmAccountEpoch.UpdateOneID(e.ID).Where(epoch.Version(e.Version + 1)).SetStopSources(raw).Exec(ctx)
}

// disable 待激活用户没有任何角色，不经普通账号启用。
func (k EntryExpiry) disable(ctx context.Context, tx *ent.Tx, member uint32) error {
	u, err := tx.User.Query().Where(user.TenantID(k.Tenant), user.ID(k.User), user.DeletedAtIsNil()).Only(ctx)
	if err != nil {
		return err
	}
	if u.Status != nil && *u.Status == user.StatusPending {
		return k.revokePending(ctx, tx, u)
	}
	// 普通停用复用平台角色和委托清退。
	_, err = accountwrite.Apply(ctx, tx, accountwrite.Input{Action: "DISABLE", TenantID: k.Tenant, UserID: k.User,
		MembershipID: member, ExpectedVersion: k.Epoch, At: k.At})
	return err
}

// revokePending 对尚未启用的专号撤票、停用并升代。
func (k EntryExpiry) revokePending(ctx context.Context, tx *ent.Tx, u *ent.User) error {
	err := tx.UserCredential.Update().Where(cred.UserID(k.User), cred.TenantID(k.Tenant), cred.StatusEQ(cred.StatusUnverified)).
		ClearActivateTokenHash().ClearResetTokenHash().Exec(ctx)
	if err != nil {
		return err
	}
	// 锁内仍为未激活状态才允许停用。
	if err = tx.User.UpdateOne(u).Where(user.StatusEQ(user.StatusPending)).SetStatus(user.StatusDisabled).Exec(ctx); err != nil {
		return err
	}
	return tx.HcmAccountEpoch.UpdateOneID(int64(k.User)).Where(epoch.Version(k.Epoch)).SetInvalidatedAt(k.At).AddVersion(1).Exec(ctx)
}
