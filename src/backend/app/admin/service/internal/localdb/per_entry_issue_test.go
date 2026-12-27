// 在完整人事约束下核实发单、账号、跟单资格和投递意图的整笔提交。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0034GuardedRollback 乱配成员与绑定时，受控引用、原单、账号和投递整笔回滚。
func TestPER0034GuardedRollback(t *testing.T) {
	f := guardedEntry(t)
	ctx, c := f.ctx, f.db.Client
	_, f.draft.Binding = f.checker()
	_, err := f.issue()
	require.Error(t, err)
	// 清点真实写入，不能仅凭返回错误推断回滚。
	require.Equal(t, 2, c.User.Query().CountX(ctx))
	require.Zero(t, c.HcmCase.Query().CountX(ctx))
	require.Zero(t, c.HcmPerEntryAccess.Query().CountX(ctx))
	require.Zero(t, c.HcmPerSecret.Query().CountX(ctx))
	require.Zero(t, c.HcmPerDelivery.Query().CountX(ctx))
}

// TestPER0034GuardedIssue 同一登记重复受理只产生一个待激活入口。
func TestPER0034GuardedIssue(t *testing.T) {
	f := guardedEntry(t)
	first, err := f.issue()
	require.NoError(t, err)
	again, err := f.issue()
	require.NoError(t, err)
	require.Equal(t, first, again)
	c, ctx := f.db.Client, f.ctx
	// 真实引用与延迟完整性函数一起验证。
	require.Equal(t, first, c.HcmPerDocket.Query().OnlyX(ctx).CaseID)
	require.Equal(t, first, c.HcmPerEntryAccess.Query().OnlyX(ctx).CaseID)
	require.Equal(t, 1, c.HcmPerRegistration.Query().CountX(ctx))
	require.Equal(t, 1, c.HcmPerDelivery.Query().CountX(ctx))
	require.Equal(t, 2, c.User.Query().CountX(ctx))
	require.Zero(t, c.HcmPerSeat.Query().CountX(ctx))
	verifyEntryGuard(t, f.db)
}

// TestPER0023Handler 同登记回查不重写经办，另一登记不能绕过同一主体与公司的在办。
func TestPER0023Handler(t *testing.T) {
	f := guardedEntry(t)
	id, err := f.issue()
	require.NoError(t, err)
	_, err = f.issue()
	require.NoError(t, err)
	c, ctx := f.db.Client, f.ctx
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, 1, c.HcmPerInvolvement.Query().CountX(ctx))
	// 原修订和经办代次都要与首次参与记录一致。
	i := c.HcmPerInvolvement.Query().OnlyX(ctx)
	require.Equal(t, "HANDLER", i.RoleCode)
	require.Equal(t, d.RevisionID, i.RevisionID)
	require.Equal(t, d.OwnerBindingID, i.RoleBindingID)
	require.Equal(t, d.OwnerEpoch, i.OwnerEpoch)
	require.Equal(t, "operator", i.RolePersonKey)
	require.Equal(t, id, c.HcmPerExclusion.Query().OnlyX(ctx).CaseID)
	f.duplicateIssue(t)
}

// duplicateIssue 再发单失败须连新登记和账号一起回滚。
func (f entryGuard) duplicateIssue(t *testing.T) {
	t.Helper()
	f.draft.Registration.Key, f.draft.Registration.Login = "second", "another"
	f.draft.Registration.Command = f.command("PER_ENTRY_ISSUE", "operator")
	_, err := f.issue()
	require.Error(t, err)
	c, ctx := f.db.Client, f.ctx
	require.Equal(t, 2, c.User.Query().CountX(ctx))
	require.Equal(t, 1, c.HcmCase.Query().CountX(ctx))
	require.Equal(t, 1, c.HcmPerRegistration.Query().CountX(ctx))
	require.Equal(t, 1, c.HcmPerDelivery.Query().CountX(ctx))
}
