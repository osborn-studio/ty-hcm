// 持有人定位与普通请求使用相同的失效规则，待入职专用会话也能定位。
package identity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestHolderSources 口令和飞书会话都能定位到同一账号，并能区分来源。
func TestHolderSources(t *testing.T) {
	f := newFixture(t)
	fromPassword, err := f.manager.Holder(f.ctx, f.login(t).Access)
	require.NoError(t, err)
	require.False(t, fromPassword.Feishu)
	tokens, err := f.manager.LoginFeishu(f.ctx, f.tenantID, f.linkFeishu())
	require.NoError(t, err)
	fromFeishu, err := f.manager.Holder(f.ctx, tokens.Access)
	require.NoError(t, err)
	require.True(t, fromFeishu.Feishu)
	// 除来源外完全相同。
	fromFeishu.Feishu = false
	require.Equal(t, fromPassword, fromFeishu)
	require.Equal(t, f.userID, fromPassword.UserID)
	require.Equal(t, f.tenantID, fromPassword.TenantID)
	require.NotEmpty(t, fromPassword.Username)
	require.EqualValues(t, 1, fromPassword.Epoch)
}

// TestHolderEntryOnly 待入职专用会话不能进普通接口，但可以定位本人。
func TestHolderEntryOnly(t *testing.T) {
	f, _ := entrySessionFixture(t, true)
	token := f.login(t)
	_, err := f.manager.Resolve(f.ctx, token.Access)
	require.ErrorIs(t, err, ErrUnauthenticated)
	got, err := f.manager.Holder(f.ctx, token.Access)
	require.NoError(t, err)
	require.Equal(t, f.userID, got.UserID)
}

// TestHolderRefused 续期令牌、到期、退出和账号变化后都不能定位。
func TestHolderRefused(t *testing.T) {
	f := newFixture(t)
	token := f.login(t)
	for _, value := range []string{"", "x", token.Refresh} {
		_, err := f.manager.Holder(f.ctx, value)
		require.ErrorIs(t, err, ErrUnauthenticated)
	}
	// 访问令牌到期后只能续期。
	late := f.login(t)
	real := f.manager.now
	f.manager.now = func() time.Time { return real().Add(accessLifetime) }
	_, err := f.manager.Holder(f.ctx, late.Access)
	require.ErrorIs(t, err, ErrUnauthenticated)
	f.manager.now = real
	require.NoError(t, f.manager.Logout(f.ctx, late.Access))
	_, err = f.manager.Holder(f.ctx, late.Access)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

// TestHolderChanged 停用、改口令、换绑人员和停用企业后立即不能定位。
func TestHolderChanged(t *testing.T) {
	for name, change := range accountChanges {
		f := newFixture(t)
		token := f.login(t)
		change(f)
		_, err := f.manager.Holder(f.ctx, token.Access)
		require.ErrorIs(t, err, ErrUnauthenticated, name)
	}
}

// TestProof 口令核对规则与登录相同，但不签发会话；事务内复核得到同一个人。
func TestProof(t *testing.T) {
	f := newFixture(t)
	for _, login := range [][2]string{{f.name, "x"}, {"nobody", f.encrypt(t, f.secret)}, {f.name, ""}} {
		_, err := f.manager.Prove(f.ctx, login[0], login[1])
		require.ErrorIs(t, err, ErrUnauthenticated)
	}
	p, err := f.manager.Prove(f.ctx, f.name, f.encrypt(t, f.secret))
	require.NoError(t, err)
	require.Empty(t, f.manager.sessions)
	require.Equal(t, []uint32{f.userID, f.tenantID}, []uint32{p.UserID(), p.TenantID()})
	tx, err := f.db.Tx(f.ctx)
	require.NoError(t, err)
	// 业务记录需要的身份来自锁内复核。
	h, err := f.manager.Recheck(f.ctx, tx, p)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	require.Equal(t, f.userID, h.UserID)
	require.EqualValues(t, 1, h.Epoch)
}

// TestProofChanged 核对口令之后账号停用、改口令或换绑人员，复核必须拒绝。
func TestProofChanged(t *testing.T) {
	for name, change := range accountChanges {
		f := newFixture(t)
		p, err := f.manager.Prove(f.ctx, f.name, f.encrypt(t, f.secret))
		require.NoError(t, err)
		change(f)
		tx, err := f.db.Tx(f.ctx)
		require.NoError(t, err)
		_, err = f.manager.Recheck(f.ctx, tx, p)
		require.ErrorIs(t, err, ErrUnauthenticated, name)
		require.NoError(t, tx.Rollback())
	}
}
