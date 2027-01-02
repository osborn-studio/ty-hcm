// 管理员当面发凭据、本人用凭据设新密码：旧登录马上结束，凭据只能用一次，失败时看不出原因。
package server_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPasswordReset 发凭据时旧登录、旧密码和飞书登录马上不能用。本人设好后能登录，绑定还在，凭据作废。
func TestPasswordReset(t *testing.T) {
	f := withPassword(t)
	openID, old := openIDFor(), f.login
	held := []any{f.enter(t, old), f.bound(t, openID, old)}
	ticket := f.issue(t)
	for _, token := range held {
		f.as(token).call(t, "me", nil, 401)
	}
	f.as("").call(t, "login", old, 401)
	require.Equal(t, []any{403, "FEISHU_ACCOUNT_UNAVAILABLE"}, reasonOf(f.open(t, openID)))
	// 新密码不合规则时凭据还能用。
	require.Equal(t, []any{400, "PASSWORD_WEAK"}, reasonOf(f.use(old["username"], ticket, encoded24(t, f.fixture, "short"))))
	// 手抄时多了空格、连字符或写成小写都认。
	f.redeem(t, " "+strings.ToLower(ticket[:4])+"-"+ticket[4:10]+" "+ticket[10:])
	f.as(f.enter(t, f.login)).call(t, "me", nil, 200)
	f.as("").call(t, "login", old, 401)
	f.reopened(t, openID)
	require.Equal(t, []any{403, "PASSWORD_RESET_INVALID"}, reasonOf(f.use(old["username"], ticket, f.sealed(t))))
	f.enter(t, f.login)
	checkPasswordReset(t, f)
}

// checkPasswordReset 发和用各一条记录，写明谁办的、给谁和到期时间。
func checkPasswordReset(t *testing.T, f *passwordBook) {
	t.Helper()
	issued, used := f.events(t, passwordIssued), f.events(t, passwordUsed)
	require.Equal(t, []int{1, 1}, []int{len(issued), len(used)})
	object := fmt.Sprintf("password:%d", f.user)
	require.Equal(t, []string{object, object}, []string{issued[0].ObjectKey, used[0].ObjectKey})
	// 管理员办理记在当时的账套下，本人办理不属于任何账套。
	require.NotNil(t, issued[0].BookID)
	require.Nil(t, used[0].BookID)
	require.NotEqual(t, strings.Split(issued[0].ActorKey, "/")[0], strings.Split(used[0].ActorKey, "/")[0])
	require.True(t, strings.HasPrefix(used[0].ActorKey, fmt.Sprintf("%d/", f.user)))
	// 发和用的到期时间相同，能对上是哪一张。有效期一天，与首次激活相同。
	var detail map[string]any
	require.NoError(t, json.Unmarshal(issued[0].Details, &detail))
	require.JSONEq(t, string(issued[0].Details), string(used[0].Details))
	require.Equal(t, []any{2, float64(f.user)}, []any{len(detail), detail["userId"]})
	until, err := time.Parse(time.RFC3339, detail["expiresAt"].(string))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(24*time.Hour), until, time.Minute)
}

// TestPasswordResetReissue 重发后旧凭据作废，新的能用。
func TestPasswordResetReissue(t *testing.T) {
	f := withPassword(t)
	first, second := f.issue(t), f.issue(t)
	require.NotEqual(t, first, second)
	require.Equal(t, []any{403, "PASSWORD_RESET_INVALID"}, reasonOf(f.use(f.login["username"], first, f.sealed(t))))
	f.redeem(t, second)
	f.enter(t, f.login)
	require.Equal(t, []int{0, 2, 1}, f.counts(t))
}

// TestPasswordResetExpired 到期的那一刻起不能用，账号保持不能登录，重发后才能继续。
func TestPasswordResetExpired(t *testing.T) {
	f := withPassword(t)
	ctx, old := viewer.NewSystemViewerContext(t.Context()), f.login
	ticket := f.issue(t)
	f.db.Client.UserCredential.Update().Where(cred.UserID(f.user), cred.ResetTokenHashNotNil()).
		SetResetTokenExpiresAt(time.Now().UTC()).ExecX(ctx)
	require.Equal(t, []any{403, "PASSWORD_RESET_INVALID"}, reasonOf(f.use(old["username"], ticket, f.sealed(t))))
	// 过期以后不恢复旧密码，被盗的密码不会又能用。
	f.as("").call(t, "login", old, 401)
	f.redeem(t, f.issue(t))
	f.enter(t, f.login)
}

// TestPasswordResetUniform 没有这个人、没发过凭据、凭据不对、别人的凭据和已用过，返回完全相同。
func TestPasswordResetUniform(t *testing.T) {
	f := withPassword(t)
	other, _ := f.member(t, "hr_a")
	name, used := f.login["username"], f.issue(t)
	f.redeem(t, used)
	live := f.issue(t)
	cases := [][]any{{"no_such_person", live}, {other["username"], live}, {name, strings.Repeat("A", 26)}, {name, used},
		// 缺一位、多一位和带特殊字符的登录名。
		{name, live[1:]}, {name, live + "A"}, {"operator' or '1'='1", live}, {" ", live}}
	code, want := f.use("operator", live, f.sealed(t))
	require.Equal(t, []any{403, "PASSWORD_RESET_INVALID"}, reasonOf(code, want))
	for n, q := range cases {
		code, got := f.use(q[0], q[1], f.sealed(t))
		require.Equal(t, 403, code, n)
		require.Equal(t, want, got, n)
	}
	// 缺项在核对之前就拒绝，与账号无关。
	for _, q := range [][]any{{"", live}, {name, ""}, {name, strings.Repeat("A", 300)}, {strings.Repeat("a", 300), live}} {
		require.Equal(t, []any{400, "PASSWORD_INVALID"}, reasonOf(f.use(q[0], q[1], f.sealed(t))))
	}
	f.redeem(t, live)
}

// TestPasswordResetThrottle 同一登录名试满 10 次受限，凭据对了也要等。别的登录名不受影响。
func TestPasswordResetThrottle(t *testing.T) {
	f := withPassword(t)
	other := &passwordBook{feishuBook: f.feishuBook}
	other.login, other.user = f.member(t, "hr_a")
	ticket, name := f.issue(t), f.login["username"]
	for range 10 {
		require.Equal(t, 403, first(f.use(name, strings.Repeat("A", 26), f.sealed(t))))
	}
	require.Equal(t, []any{429, "LOGIN_TOO_FREQUENT"}, reasonOf(f.use(name, ticket, f.sealed(t))))
	other.redeem(t, other.issue(t))
	f.enter(t, other.login)
	// 没有这个人时次数一样算，看不出账号在不在。
	for range 10 {
		require.Equal(t, 403, first(f.use("no_such_person", ticket, f.sealed(t))))
	}
	require.Equal(t, 429, first(f.use("no_such_person", ticket, f.sealed(t))))
}

// TestPasswordResetAfterGuesses 忘记密码的人已经把登录次数用完，拿到凭据仍能马上设密码并登录。
func TestPasswordResetAfterGuesses(t *testing.T) {
	f := withPassword(t)
	wrong := f.with(f.sealed(t))
	for range 10 {
		f.as("").call(t, "login", wrong, 401)
	}
	f.as("").call(t, "login", f.login, 429)
	f.redeem(t, f.issue(t))
	f.enter(t, f.login)
}

// first 只取状态码。
func first(code int, _ object) int { return code }
