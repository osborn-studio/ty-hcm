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
