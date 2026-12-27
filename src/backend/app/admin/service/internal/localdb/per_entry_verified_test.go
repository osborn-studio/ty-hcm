// 登记在同一原单内核实，关联失败一并回滚，不建正式人员。
package localdb

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0023Verified 发单与重复请求都以当前修订处理，登记关联只在首次受理触发。
func TestPER0023Verified(t *testing.T) {
	f := guardedEntry(t)
	count := 0
	f.draft.Registration.AfterVerified = func(ctx context.Context, tx *ent.Tx, v data.VerifiedEntry) error {
		count++
		f.assertAssociation23(t, tx, v)
		if count == 1 {
			return roles.ErrConflict
		}
		return nil
	}
	// 首次关联失败应整笔回滚，重试成功后再查原命令。
	_, err := f.issue()
	require.ErrorIs(t, err, roles.ErrConflict)
	require.Zero(t, f.db.Client.HcmPerRegistration.Query().CountX(f.ctx))
	require.Zero(t, f.db.Client.HcmPerEntryAccess.Query().CountX(f.ctx))
	f.replayVerified23(t)
	require.Equal(t, 2, count)
	verifyEntryGuard(t, f.db)
}

// replayVerified23 同一发单重试成功后再次查回执，不能触发第三次关联。
func (f entryGuard) replayVerified23(t *testing.T) {
	t.Helper()
	id, err := f.issue()
	require.NoError(t, err)
	again, err := f.issue()
	require.NoError(t, err)
	require.Equal(t, id, again)
}

// assertAssociation23 关联服务必须读到同一事务内的新核实版本和当前修订。
func (f entryGuard) assertAssociation23(t *testing.T, tx *ent.Tx, v data.VerifiedEntry) {
	t.Helper()
	ctx := f.ctx
	r := tx.HcmPerRegistration.GetX(ctx, v.ID)
	d := tx.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, "VERIFIED", r.State)
	require.Equal(t, f.draft.Registration.VerifiedRef, *r.VerifiedRef)
	require.Equal(t, r.Version, v.Version)
	require.Equal(t, d.RevisionID, v.Revision)
	require.Equal(t, d.CaseID, *r.CaseID)
}

// TestPER0023MissingAssociation 未装配档案关联时，原单、开户、入口和通知一起撤销。
func TestPER0023MissingAssociation(t *testing.T) {
	f := guardedEntry(t)
	f.draft.Registration.AfterVerified = nil
	c, ctx := f.db.Client, f.ctx
	users := c.User.Query().CountX(ctx)
	_, err := f.issue()
	require.Error(t, err)
	require.ErrorIs(t, err, data.ErrPERDependency)
	require.NotErrorIs(t, err, roles.ErrForbidden)
	// 不得把未接误认为新人，也不得留下受理结果。
	require.Equal(t, users, c.User.Query().CountX(ctx))
	require.Zero(t, c.HcmCase.Query().CountX(ctx))
	require.Zero(t, c.HcmPerRegistration.Query().CountX(ctx))
	require.Zero(t, c.HcmPerEntryAccess.Query().CountX(ctx))
	require.Zero(t, c.HcmPerDelivery.Query().CountX(ctx))
	verifyEntryGuard(t, f.db)
}

// TestPER0023MissingTransfer 未装配关联时，误开号旧入口及登记均保留。
func TestPER0023MissingTransfer(t *testing.T) {
	f := issuedGuard(t)
	op, k := f.transferOwner(t)
	k.Original.AfterVerified = nil
	c, ctx := f.db.Client, f.ctx
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	before := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	err := f.write(func(tx *ent.Tx) error { return op.Transfer(ctx, tx, d.RevisionID, k) })
	require.Error(t, err)
	require.ErrorIs(t, err, data.ErrPERDependency)
	require.NotErrorIs(t, err, roles.ErrForbidden)
	// 复核已做的收权和新授权须同时撤销。
	old, err := json.Marshal(before)
	require.NoError(t, err)
	current, err := json.Marshal(c.HcmPerEntryAccess.Query().OnlyX(ctx))
	require.NoError(t, err)
	require.JSONEq(t, string(old), string(current))
	require.Equal(t, k.RegistrationVersion, c.HcmPerRegistration.GetX(ctx, before.RegistrationID).Version)
	require.Equal(t, k.Previous.Epoch, c.HcmAccountEpoch.GetX(ctx, before.UserID).Version)
	verifyEntryGuard(t, f.db)
}

// checkRegistration23 新人和原账号分开核对，后者必须已建合成档案。
func checkRegistration23(ctx context.Context, tx *ent.Tx, v data.VerifiedEntry) error {
	r, err := tx.HcmPerRegistration.Get(ctx, v.ID)
	if err != nil {
		return err
	}
	// 本线夹具在开户后才创建正式档案，改归属时已有一个原档案。
	if r.SubjectKey != "other" {
		return nil
	}
	_, err = tx.HcmPerPerson.Query().OnlyID(ctx)
	return err
}
