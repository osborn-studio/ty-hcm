// 账号升代后，已取消单的到期任务仍能办完，早已对不上的入口不恢复。
package data

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPERKeepEntriesExpiry 入口升到新代次，任务原样不动，到期照常收回。
func TestPERKeepEntriesExpiry(t *testing.T) {
	s := dueEntryExpiry(t)
	before := s.entry(t)
	s.keep(t, before.TenantID, before.UserID)
	now := s.client.HcmPerEntryAccess.GetX(s.ctx, before.ID)
	require.Equal(t, before.Epoch+1, now.Epoch)
	require.True(t, before.ExpiresAt.Equal(*now.ExpiresAt))
	require.Equal(t, s.task.PayloadDigest, s.client.HcmPerDelivery.GetX(s.ctx, s.task.ID).PayloadDigest)
	s.raise(before.UserID)
	done, err := RunDueEntryExpiry(s.ctx, s.client, s.due)
	require.NoError(t, err)
	require.Equal(t, 1, done)
	require.Equal(t, "INVALID", s.client.HcmPerEntryAccess.GetX(s.ctx, before.ID).State)
}

// TestPERKeepEntriesStale 入口已经落后于账号时不跟着升代，到期任务也不能据此收回。
func TestPERKeepEntriesStale(t *testing.T) {
	s := dueEntryExpiry(t)
	before := s.entry(t)
	s.raise(before.UserID)
	s.keep(t, before.TenantID, before.UserID)
	require.Equal(t, before.Epoch, s.client.HcmPerEntryAccess.GetX(s.ctx, before.ID).Epoch)
	done, err := RunDueEntryExpiry(s.ctx, s.client, s.due)
	require.Error(t, err)
	require.Zero(t, done)
	require.Equal(t, "CANCELLED", s.client.HcmPerEntryAccess.GetX(s.ctx, before.ID).State)
}

// TestPERKeepEntriesAltered 取消后被单独改过的入口，原任务不能再用。
func TestPERKeepEntriesAltered(t *testing.T) {
	s := dueEntryExpiry(t)
	s.client.HcmPerEntryAccess.UpdateOne(s.entry(t)).AddVersion(1).ExecX(s.ctx)
	done, err := RunDueEntryExpiry(s.ctx, s.client, s.due)
	require.Error(t, err)
	require.Zero(t, done)
}

// entry 到期任务指向的那条已取消入口，隔离样本里还有别的入口。
func (s expiryDue) entry(t *testing.T) *ent.HcmPerEntryAccess {
	t.Helper()
	id, err := strconv.ParseInt(s.task.TargetRef, 10, 64)
	require.NoError(t, err)
	return s.client.HcmPerEntryAccess.GetX(s.ctx, id)
}

// keep 在独立事务里让入口跟随账号。
func (s expiryDue) keep(t *testing.T, tenant, user int64) {
	t.Helper()
	tx, err := s.client.Tx(s.ctx)
	require.NoError(t, err)
	require.NoError(t, KeepEntries(s.ctx, tx, tenant, []int64{user}))
	require.NoError(t, tx.Commit())
}

// raise 账号升一代，旧登录随之失效。
func (s expiryDue) raise(user int64) {
	s.client.HcmAccountEpoch.UpdateOneID(user).AddVersion(1).ExecX(s.ctx)
}
