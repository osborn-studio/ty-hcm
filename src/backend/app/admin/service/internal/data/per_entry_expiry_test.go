// 取消满三十天时只回收本单，仍有工作或新单不得停用账号。
package data

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
	"time"
)

// cancelledEntry 准备有当前登录凭据的已取消专号。
func cancelledEntry(t *testing.T) (context.Context, *ent.Client, EntryExpiry) {
	ctx, c, a := activationFixture(t)
	ticket := issueForEntry(t, ctx, c, a)
	a.Command++
	a.Operator = a.User
	require.NoError(t, consumeForEntry(ctx, c, a, ticket))
	// 激活后取消按新代次计算。
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	row := tx.HcmPerEntryAccess.Query().Order(ent.Desc("id")).FirstX(ctx)
	k := EntryExpiry{Tenant: a.Tenant, User: a.User, Command: 24, Access: row.ID, Epoch: 2, Version: row.Version, At: a.At}
	require.NoError(t, CancelEntry(ctx, tx, k))
	require.NoError(t, tx.Commit())
	k.Version++
	k.At = k.At.Add(30 * 24 * time.Hour)
	return ctx, c, k
}

// TestPER0024Expiry 截止前一微秒不可提前停，满期回收并使原会话失效。
func TestPER0024Expiry(t *testing.T) {
	ctx, c, k := cancelledEntry(t)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	early := k
	early.At = k.At.Add(-time.Microsecond)
	require.Error(t, ExpireEntry(ctx, tx, early))
	require.NoError(t, ExpireEntry(ctx, tx, k))
	require.NoError(t, tx.Commit())
	require.Equal(t, "DISABLED", string(*c.User.Query().OnlyX(ctx).Status))
	require.Equal(t, int64(3), c.HcmAccountEpoch.Query().OnlyX(ctx).Version)
	require.Equal(t, "INVALID", c.HcmPerEntryAccess.GetX(ctx, k.Access).State)
}

// TestPER0024Keep 有效工作和另一个新单分别保护原账号。
func TestPER0024Keep(t *testing.T) {
	for _, employed := range []bool{true, false} {
		ctx, c, k := cancelledEntry(t)
		if employed {
			r := c.HcmPerEntryAccess.GetX(ctx, k.Access)
			subject := c.HcmPersonBinding.GetX(ctx, *r.BindingID).PersonKey
			profileEmployment(ctx, c, profilePerson(ctx, c, subject, nil).ID, "UTC")
		}
		// 无工作时构造另一未到期的有效原单。
		if !employed {
			r := c.HcmPerEntryAccess.GetX(ctx, k.Access)
			c.HcmPerEntryAccess.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID + 1).SetMemberID(r.MemberID).
				SetRegistrationID(r.RegistrationID + 1).SetUserID(r.UserID).SetEpoch(r.Epoch).SetBindingID(*r.BindingID).SetState("WRITABLE").SetDedicated(true).ExecX(ctx)
		}
		tx, err := c.Tx(ctx)
		require.NoError(t, err)
		require.NoError(t, ExpireEntry(ctx, tx, k))
		require.NoError(t, tx.Commit())
		require.Equal(t, "NORMAL", string(*c.User.Query().OnlyX(ctx).Status))
		require.Equal(t, "INVALID", c.HcmPerEntryAccess.GetX(ctx, k.Access).State)
	}
}
