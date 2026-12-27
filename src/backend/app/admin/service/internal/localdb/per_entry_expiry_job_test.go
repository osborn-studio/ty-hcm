// 到期回查按持久指令分派，不能用通知单号或请求中的企业充当服务身份。
package localdb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0024ExpiryJob 在有延迟约束的原单上撤票，拒绝提前办理、错任务和并发重放。
func TestPER0024ExpiryJob(t *testing.T) {
	f := issuedGuard(t)
	c, ctx := f.db.Client, f.ctx
	notify := c.HcmPerDelivery.Query().OnlyX(ctx)
	r := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	k := data.EntryExpiry{Tenant: f.hr.TenantID, User: uint32(r.UserID), Epoch: r.Epoch, Access: r.ID, Version: r.Version,
		Command: f.command("cancel", "operator"), At: f.draft.Registration.At}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.CancelEntry(ctx, tx, k) }))
	task := c.HcmPerDelivery.Query().Order(ent.Desc("id")).FirstX(ctx)
	require.Equal(t, "ENTRY_EXPIRY", task.Kind)
	due := k.At.Add(30 * 24 * time.Hour)
	require.True(t, task.NextAt.Equal(due))
	// 拒绝误领通知和提前领取，满期后仅一条任务可成功。
	require.Error(t, f.write(func(tx *ent.Tx) error { return data.RunEntryExpiry(ctx, tx, notify, due) }))
	require.Error(t, f.write(func(tx *ent.Tx) error { return data.RunEntryExpiry(ctx, tx, task, due.Add(-time.Microsecond)) }))
	require.Equal(t, "CANCELLED", c.HcmPerEntryAccess.GetX(ctx, r.ID).State)
	loser := f.compete(t, func(tx *ent.Tx, _ int64) error { return data.RunEntryExpiry(ctx, tx, task, due) }, "operator")
	require.ErrorIs(t, loser, roles.ErrConflict)
	require.Equal(t, "INVALID", c.HcmPerEntryAccess.GetX(ctx, r.ID).State)
	require.Equal(t, "DISABLED", string(*c.User.GetX(ctx, k.User).Status))
	require.Equal(t, "CONFIRMED", c.HcmPerDelivery.GetX(ctx, task.ID).State)
	verifyEntryGuard(t, f.db)
}

// TestPER0024ExpiryEmployed 激活后在两家公司任职，后台不允许只凭取消时的专号标志停号。
func TestPER0024ExpiryEmployed(t *testing.T) {
	f := guardedEntry(t)
	f.draft.Registration.Subject = "subject"
	_, err := f.issue()
	require.NoError(t, err)
	use := f.ticket(t)
	use.Verified.Command = f.command("consume", "subject")
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.ConsumeActivation(f.ctx, tx, use) }))
	c, ctx := f.db.Client, f.ctx
	r := c.HcmPerEntryAccess.Query().Order(ent.Desc("id")).FirstX(ctx)
	k := data.EntryExpiry{Tenant: f.hr.TenantID, User: uint32(r.UserID), Epoch: r.Epoch, Access: r.ID, Version: r.Version,
		Command: f.command("cancel", "operator"), At: f.draft.Registration.At}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.CancelEntry(ctx, tx, k) }))
	task := c.HcmPerDelivery.Query().Order(ent.Desc("id")).FirstX(ctx)
	// 取消后才新增的工作也必须保护已启用的本人账号。
	f.works(t, f.person(c.HcmPerDocket.Query().OnlyX(ctx).RevisionID))
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RunEntryExpiry(ctx, tx, task, task.NextAt) }))
	require.Equal(t, "INVALID", c.HcmPerEntryAccess.GetX(ctx, r.ID).State)
	require.Equal(t, "NORMAL", string(*c.User.GetX(ctx, k.User).Status))
	require.Equal(t, k.Epoch, c.HcmAccountEpoch.GetX(ctx, r.UserID).Version)
	verifyEntryGuard(t, f.db)
}
