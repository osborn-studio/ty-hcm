// 个人令牌的持有人与网页登录用同一套核对：能进的账套相同，账号变化以后同样失效。
package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// holder 用网页登录取得持有人。
func (f fixture) holder(t *testing.T, token string) AgentHolder {
	t.Helper()
	h, err := WithAgentHolder(f.ctx, f.manager, token, func(_ context.Context, _ *ent.Client, h AgentHolder) (AgentHolder, error) {
		return h, nil
	})
	require.NoError(t, err)
	return h
}

// byKey 用令牌记下的依据重新核对。
func (f fixture) byKey(k AgentKey) (AgentHolder, error) {
	return f.manager.AgentHolder(f.ctx, f.db, k)
}

// TestAgentHolderEnter 进账套的结果与网页选账完全相同，没有资格的账套进不去。
func TestAgentHolderEnter(t *testing.T) {
	f := selectFixture(t)
	f.management(t)
	token := f.login(t)
	web := f.bookActor(t, token)
	h, err := f.byKey(f.holder(t, token.Access).Key)
	require.NoError(t, err)
	books, err := h.Books(f.ctx)
	require.NoError(t, err)
	require.Len(t, books, 2)
	require.Equal(t, web.Books, books)
	got, err := h.Enter(f.ctx, books[1].ID)
	require.NoError(t, err)
	require.True(t, got.ContextCurrent())
	// 除选账凭据外，账套、角色和管理资格逐项相同。
	want := f.bookActor(t, f.pickBook(t, token, books[1].ID))
	want.Choice, got.Choice = nil, nil
	require.Equal(t, want, got)
	refuseBooks(t, f, h, 0, -1, books[1].ID+100)
}

// refuseBooks 这几个账套都进不去。
func refuseBooks(t *testing.T, f fixture, h AgentHolder, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		_, err := h.Enter(f.ctx, id)
		require.ErrorIs(t, err, ErrBookForbidden)
	}
}

// TestAgentHolderPlain 不看账套的身份没有角色，也不能当成已选账套。
func TestAgentHolderPlain(t *testing.T) {
	f := selectFixture(t)
	h := f.holder(t, f.login(t).Access)
	a := h.Plain()
	require.False(t, a.ContextCurrent() || a.Admin)
	require.Empty(t, a.Roles)
	require.Zero(t, a.BookID)
	require.Equal(t, []uint32{f.userID, f.tenantID, f.memberID}, []uint32{a.UserID, a.TenantID, a.MembershipID})
	// 权限撤销后，令牌还认得人，但进不了账套。
	f.db.HcmBook.Update().SetStatus("DISABLED").ExecX(f.ctx)
	h, err := f.byKey(h.Key)
	require.NoError(t, err)
	_, err = h.Enter(f.ctx, 1)
	require.ErrorIs(t, err, ErrBookForbidden)
}

// TestAgentHolderChanged 停用、改口令、换绑、停用企业、推进代次和换成员后，令牌马上失效。
func TestAgentHolderChanged(t *testing.T) {
	changes := map[string]func(fixture){
		"推进代次": func(f fixture) { f.db.HcmAccountEpoch.UpdateOneID(int64(f.userID)).AddVersion(1).ExecX(f.ctx) },
		"成员失效": func(f fixture) {
			f.db.Membership.UpdateOneID(f.memberID).SetEndAt(time.Now().Add(-time.Hour)).ExecX(f.ctx)
		},
	}
	// 停用、改口令这几种与飞书登录用同一份清单。
	for name, change := range accountChanges {
		changes[name] = change
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			key := f.holder(t, f.login(t).Access).Key
			_, err := f.byKey(key)
			require.NoError(t, err)
			// 变化以后，同一份依据不再认得出人。
			change(f)
			_, err = f.byKey(key)
			require.ErrorIs(t, err, ErrUnauthenticated)
		})
	}
}

// TestAgentHolderFeishu 从飞书登录的人签发的令牌不记绑定，解绑以后照常有效。
func TestAgentHolderFeishu(t *testing.T) {
	f := newFixture(t)
	id := f.linkFeishu()
	token := f.loginFeishu(t, id)
	key := f.holder(t, token.Access).Key
	require.Equal(t, f.holder(t, f.login(t).Access).Key, key)
	unlinkFeishu(f.ctx, f.db, id)
	f.dead(t, token)
	_, err := f.byKey(key)
	require.NoError(t, err)
}

// TestAgentHolderDedicated 入职专用账号能认出来，但没有可进的账套。
func TestAgentHolderDedicated(t *testing.T) {
	f, _ := entrySessionFixture(t, true)
	f.manager.EnableBookSelection()
	h := f.holder(t, f.login(t).Access)
	require.True(t, h.Profile.Dedicated)
	require.Equal(t, h.Key.Binding, h.Profile.Binding)
	books, err := h.Books(f.ctx)
	require.NoError(t, err)
	require.Empty(t, books)
	_, err = h.Enter(f.ctx, 12)
	require.ErrorIs(t, err, ErrBookForbidden)
}

// TestAgentKeyOf 管理员取到的依据与本人登录时相同，账号停用后取不到。
func TestAgentKeyOf(t *testing.T) {
	f := newFixture(t)
	key := f.holder(t, f.login(t).Access).Key
	got, ok, err := f.manager.AgentKeyOf(f.ctx, f.db, f.tenantID, f.userID)
	require.True(t, ok && err == nil)
	require.Equal(t, key, got)
	_, ok, err = f.manager.AgentKeyOf(f.ctx, f.db, f.tenantID+1, f.userID)
	require.True(t, !ok && err == nil)
	accountChanges["停用账号"](f)
	_, ok, err = f.manager.AgentKeyOf(f.ctx, f.db, f.tenantID, f.userID)
	require.True(t, !ok && err == nil)
}

// TestAgentHolderLogout 读取途中退出登录，已读到的内容不交给调用方。
func TestAgentHolderLogout(t *testing.T) {
	f := newFixture(t)
	token := f.login(t)
	read := func(ctx context.Context, _ *ent.Client, _ AgentHolder) (string, error) {
		return "内容", f.manager.Logout(ctx, token.Access)
	}
	out, err := WithAgentHolder(f.ctx, f.manager, token.Access, read)
	require.ErrorIs(t, err, ErrUnauthenticated)
	require.Empty(t, out)
	// 读取方自己的错误原样返回，不带半份内容。
	failed := errors.New("读取失败")
	out, err = WithAgentHolder(f.ctx, f.manager, f.login(t).Access, func(context.Context, *ent.Client, AgentHolder) (string, error) { return "一半", failed })
	require.ErrorIs(t, err, failed)
	require.Empty(t, out)
}
