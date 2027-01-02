// 本人资料的会话入口：只认当前令牌，绑定编号来自会话，专用会话读完后仍是专用会话。
package identity

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// profileScope0003 只取回入口给出的范围，用来核对身份来源。
func profileScope0003(f fixture, token string) (ProfileScope, error) {
	return WithProfileSession(f.ctx, f.manager, token, func(_ context.Context, _ *ent.Client, k ProfileScope) (ProfileScope, error) {
		return k, nil
	})
}

// TestPERSelf0003Scope 未绑定、已绑定和专用账号给出的范围各不相同，均不需要选账。
func TestPERSelf0003Scope(t *testing.T) {
	f := newFixture(t)
	got, err := profileScope0003(f, f.login(t).Access)
	require.NoError(t, err)
	require.Zero(t, got.Binding)
	require.False(t, got.Dedicated)
	require.Equal(t, f.tenantID, got.Tenant)
	// 普通在职账号带本人绑定，不带专用标记。
	f, e := entrySessionFixture(t, false)
	got, err = profileScope0003(f, f.login(t).Access)
	require.NoError(t, err)
	require.Equal(t, *e.BindingID, got.Binding)
	require.False(t, got.Dedicated)
	require.False(t, got.At.IsZero())
}

// TestPERSelf0003Dedicated 专用账号可以进入本人资料，但原会话不能因此取得普通权限。
func TestPERSelf0003Dedicated(t *testing.T) {
	f, e := entrySessionFixture(t, true)
	// 选账登录在正式库上要求企业授权锁行真实存在。
	f.db.HcmTenantGuard.Create().SetID(int64(f.tenantID)).ExecX(f.ctx)
	f.manager.EnableBookSelection()
	token := f.login(t).Access
	got, err := profileScope0003(f, token)
	require.NoError(t, err)
	require.True(t, got.Dedicated)
	require.Equal(t, *e.BindingID, got.Binding)
	// 读取之后普通身份和选账仍然拒绝。
	_, err = f.manager.Resolve(f.ctx, token)
	require.ErrorIs(t, err, ErrUnauthenticated)
	_, err = f.manager.SelectBook(f.ctx, token, e.BookID)
	require.Error(t, err)
}

// TestPERSelf0003Member 成员关系失效后不再认绑定，只能得到没有关联的结果。
func TestPERSelf0003Member(t *testing.T) {
	f, _ := entrySessionFixture(t, false)
	token := f.login(t).Access
	f.db.Membership.UpdateOneID(f.memberID).SetStatus("DISABLED").ExecX(f.ctx)
	got, err := profileScope0003(f, token)
	require.NoError(t, err)
	require.Zero(t, got.Binding)
}

// revokes0003 三种收回访问的做法，都在登录之后发生。
var revokes0003 = map[string]func(*testing.T, fixture, *ent.HcmPerEntryAccess){
	"停用": func(_ *testing.T, f fixture, _ *ent.HcmPerEntryAccess) {
		f.db.User.UpdateOneID(f.userID).SetStatus("DISABLED").ExecX(f.ctx)
	},
	"改密码": func(t *testing.T, f fixture, _ *ent.HcmPerEntryAccess) {
		hash, err := password.NewBCryptCrypto(4).Encrypt("合成新口令")
		expect(t, err, nil)
		f.db.UserCredential.Update().SetCredential(hash).ExecX(f.ctx)
	},
	"解除绑定": func(_ *testing.T, f fixture, e *ent.HcmPerEntryAccess) {
		f.db.HcmPersonBinding.UpdateOneID(*e.BindingID).SetEndedAt(time.Now()).ExecX(f.ctx)
	},
}

// TestPERSelf0003Revoked 停用、改密码和解除绑定之后，原令牌的下一次读取即被拒绝。
func TestPERSelf0003Revoked(t *testing.T) {
	for name, revoke := range revokes0003 {
		t.Run(name, func(t *testing.T) {
			f, e := entrySessionFixture(t, false)
			token := f.login(t).Access
			_, err := profileScope0003(f, token)
			require.NoError(t, err)
			revoke(t, f, e)
			_, err = profileScope0003(f, token)
			require.ErrorIs(t, err, ErrUnauthenticated)
		})
	}
}

// TestPERSelf0003During 读取途中退出或轮换时，已经读到的内容不能带出。
func TestPERSelf0003During(t *testing.T) {
	for name, leave := range map[string]func(fixture, Tokens) error{
		"退出": func(f fixture, tok Tokens) error { return f.manager.Logout(f.ctx, tok.Access) },
		"轮换": func(f fixture, tok Tokens) error {
			// 读取事务占着唯一的测试连接，这里直接走续期的内存轮换。
			k := sha256.Sum256([]byte(tok.Refresh))
			_, err := f.manager.rotate(k, f.manager.lookup(k))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := entrySessionFixture(t, false)
			tok := f.login(t)
			got, err := WithProfileSession(f.ctx, f.manager, tok.Access, func(context.Context, *ent.Client, ProfileScope) (string, error) {
				return "合成内容", leave(f, tok)
			})
			require.ErrorIs(t, err, ErrUnauthenticated)
			require.Empty(t, got)
		})
	}
}

// TestPERSelf0003Token 续期凭据和空令牌都不能当作访问令牌使用。
func TestPERSelf0003Token(t *testing.T) {
	f, _ := entrySessionFixture(t, false)
	for _, token := range []string{"", f.login(t).Refresh} {
		_, err := profileScope0003(f, token)
		require.ErrorIs(t, err, ErrUnauthenticated)
	}
}
