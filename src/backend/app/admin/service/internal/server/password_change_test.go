// 本人改密码：旧登录全部结束，绑定保留，输错和同时提交都不会留下半成品。
package server_test

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPasswordChange 两台设备和飞书登录全部结束，旧密码不能用，新密码能用。飞书绑定还在，再打开直接进入。
func TestPasswordChange(t *testing.T) {
	f := withPassword(t)
	openID, next := openIDFor(), f.sealed(t)
	first := f.as("").call(t, "login", f.login, 200)
	held := []any{first["access_token"], f.enter(t, f.login), f.bound(t, openID, f.login)}
	before := f.epoch(t)
	// 在第二台设备上改。返回里没有令牌，本机也要重新登录。
	code, out := f.change(held[1], f.login["password"], next)
	require.Equal(t, 200, code, out)
	require.Empty(t, out)
	for _, token := range held {
		f.as(token).call(t, "me", nil, 401)
	}
	f.as("").call(t, "refresh-token", object{"grant_type": "refresh_token", "refresh_token": first["refresh_token"]}, 401)
	f.as("").call(t, "login", f.login, 401)
	f.as(f.enter(t, f.with(next))).call(t, "me", nil, 200)
	f.reopened(t, openID)
	require.Equal(t, before+1, f.epoch(t))
	checkPasswordChange(t, f, before)
}

// checkPasswordChange 业务记录写明本人和改之前的代次，不属于任何账套。
func checkPasswordChange(t *testing.T, f *passwordBook, epoch int64) {
	t.Helper()
	rows := f.events(t, passwordChanged)
	require.Len(t, rows, 1)
	require.Nil(t, rows[0].BookID)
	require.Equal(t, "COMPLETED", rows[0].Outcome)
	require.Equal(t, fmt.Sprintf("password:%d", f.user), rows[0].ObjectKey)
	require.True(t, strings.HasPrefix(rows[0].ActorKey, fmt.Sprintf("%d/", f.user)))
	require.True(t, strings.HasSuffix(rows[0].ActorKey, fmt.Sprintf("/%d", epoch)))
	require.JSONEq(t, fmt.Sprintf(`{"userId":%d}`, f.user), string(rows[0].Details))
}

// TestPasswordChangeRefused 旧密码不对不退出登录。新旧相同和不合规则的新密码都拒绝，密码不变。
func TestPasswordChangeRefused(t *testing.T) {
	f := withPassword(t)
	held, old, next := f.enter(t, f.login), f.login["password"], f.sealed(t)
	for n, q := range badChanges(t, f, next) {
		require.Equal(t, []any{q.code, q.reason}, reasonOf(f.change(held, q.old, q.next)), n)
	}
	// 没有登录和登录无效都不能改。
	for _, token := range []any{"", rand.Text()} {
		code, _ := f.change(token, old, next)
		require.Equal(t, 401, code)
	}
	f.as(held).call(t, "me", nil, 200)
	f.enter(t, f.login)
	require.Equal(t, []int{0, 0, 0}, f.counts(t))
}

// badChange 一种不该改成的提交。
type badChange struct {
	old, next any    // 提交的两项
	code      int    // 状态码
	reason    string // 原因码
}

// badChanges 旧密码不对、新旧相同、缺项和不合规则的新密码。
func badChanges(t *testing.T, f *passwordBook, next any) []badChange {
	t.Helper()
	old := f.login["password"]
	seal := func(text string) any { return encoded24(t, f.fixture, text) }
	return []badChange{
		{seal(rand.Text()), next, 403, "PASSWORD_WRONG"}, {old, old, 400, "PASSWORD_SAME"},
		{"", next, 400, "PASSWORD_INVALID"}, {old, "", 400, "PASSWORD_INVALID"},
		// 太短、全是空白、超过 72 字节、不是约定的密文。
		{old, seal(rand.Text()[:11]), 400, "PASSWORD_WEAK"}, {old, seal(strings.Repeat(" ", 12)), 400, "PASSWORD_WEAK"},
		{old, seal(strings.Repeat("字", 25)), 400, "PASSWORD_WEAK"}, {old, rand.Text(), 400, "PASSWORD_WEAK"},
		{old, strings.Repeat("A", 1025), 400, "PASSWORD_INVALID"},
	}
}

// TestPasswordChangeThrottle 旧密码输错与登录共用次数，用完后两处都受限，输对也不行。
func TestPasswordChangeThrottle(t *testing.T) {
	f := withPassword(t)
	held, wrong := f.enter(t, f.login), f.sealed(t)
	for range 6 {
		require.Equal(t, []any{403, "PASSWORD_WRONG"}, reasonOf(f.change(held, wrong, f.sealed(t))))
	}
	for range 4 {
		f.as("").call(t, "login", f.with(wrong), 401)
	}
	require.Equal(t, []any{429, "LOGIN_TOO_FREQUENT"}, reasonOf(f.change(held, f.login["password"], f.sealed(t))))
	f.as("").call(t, "login", f.login, 429)
	// 不合规则的新密码不占次数，先说明哪里不对。
	require.Equal(t, []any{400, "PASSWORD_WEAK"}, reasonOf(f.change(held, f.login["password"], wrong[:8])))
	require.Equal(t, []int{0, 0, 0}, f.counts(t))
}

// TestPasswordChangeTogether 两台设备同时改，只成功一个，最后能用的就是成功的那个。
func TestPasswordChangeTogether(t *testing.T) {
	f := withPassword(t)
	for round := range 4 {
		one, two := f.enter(t, f.login), f.enter(t, f.login)
		next := []string{f.sealed(t), f.sealed(t)}
		codes, _ := race(func() (int, object) { return f.change(one, f.login["password"], next[0]) },
			func() (int, object) { return f.change(two, f.login["password"], next[1]) })
		// 后到的一方要么看到登录已经结束，要么旧密码已经不对。
		won := 0
		if codes[1] == 200 {
			won = 1
		}
		require.Equal(t, 200, codes[won])
		require.Contains(t, []int{401, 403}, codes[1-won])
		f.as("").call(t, "login", f.with(next[1-won]), 401)
		f.login = f.with(next[won])
		require.Equal(t, []int{round + 1, 0, 0}, f.counts(t))
	}
}
