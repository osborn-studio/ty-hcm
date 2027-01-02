// 绑定和本人解绑的限速、输入检查、日志和异常隔离。事务和并发在真实 PostgreSQL 用例中验证。
package service

import (
	"context"
	"testing"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/identity"
)

// TestFeishuBindThrottle 绑定输错口令与口令登录共用同一账号计数，换凭据也不能多试。
func TestFeishuBindThrottle(t *testing.T) {
	f := newFeishuFixture(t)
	third, wrong := f.bindPage(t, person()), f.seal(t, "wrong-password")
	// 两张凭据各用完 5 次机会，正好到账号加来源的 10 次。
	for _, ticket := range []string{f.bindPage(t, person()), f.bindPage(t, person())} {
		for range 5 {
			_, got := f.bind(t, gateOwnerAddr, ticket, wrong)
			require.EqualValues(t, 403, got.code)
		}
	}
	// 第 11 次起即使口令正确也不核对，绑定和口令登录都受限。
	for range 6 {
		_, got := f.bind(t, gateOwnerAddr, third, f.sealed)
		require.EqualValues(t, 429, got.code)
		require.Equal(t, "LOGIN_TOO_FREQUENT", got.reason)
		require.NotEmpty(t, got.retry)
	}
	_, got := f.login(t, gateOwnerAddr, "owner", f.sealed)
	require.EqualValues(t, 429, got.code)
	// 受限没有消耗绑定页的机会，换一个来源仍可以完成。
	out, got := f.bind(t, gateOtherAddr, third, f.sealed)
	require.Zero(t, got.code, got)
	require.Equal(t, "SIGNED_IN", out.Outcome)
}

// TestFeishuUnbindThrottle 本人解绑输错口令同样计入口令登录。
func TestFeishuUnbindThrottle(t *testing.T) {
	f := newFeishuFixture(t)
	held, _ := f.login(t, gateOwnerAddr, "owner", f.sealed)
	wrong := &api.FeishuUnbindRequest{Password: f.seal(t, "wrong-password")}
	for range 10 {
		_, err := f.platform.UnbindFeishu(gateContext(t, gateOwnerAddr, &gateCall{token: held.AccessToken}), wrong)
		require.Equal(t, "FEISHU_PASSWORD_WRONG", kerr.Reason(err))
	}
	_, err := f.platform.UnbindFeishu(gateContext(t, gateOwnerAddr, &gateCall{token: held.AccessToken}), wrong)
	require.EqualValues(t, 429, kerr.Code(err))
	_, got := f.login(t, gateOwnerAddr, "owner", f.sealed)
	require.EqualValues(t, 429, got.code)
}

// TestFeishuBindOtherTenant 其他企业的账号即使口令正确也与口令错误相同，并计入错误次数。
func TestFeishuBindOtherTenant(t *testing.T) {
	f := newFeishuFixture(t)
	f.config.TenantID++
	f.platform.Feishu = feishu.New(f.db, f.config, f.remote)
	ticket := f.bindPage(t, person())
	_, got := f.bind(t, gateOwnerAddr, ticket, f.sealed)
	require.Equal(t, gateAnswer{code: 403, reason: "FEISHU_BIND_REFUSED", message: "账号或口令不对。还可以再试 4 次"}, got)
}

// TestFeishuBindInput 空值、超长和伪造的凭据直接拒绝，不占用口令机会。
func TestFeishuBindInput(t *testing.T) {
	f := newFeishuFixture(t)
	ticket, long := f.bindPage(t, person()), string(make([]byte, 1025))
	for _, in := range []*api.FeishuBindRequest{nil, {}, {Ticket: ticket, Username: "owner"}, {Ticket: ticket, Password: f.sealed},
		{Ticket: ticket, Username: long, Password: f.sealed}, {Ticket: ticket, Username: "owner", Password: long}} {
		_, err := f.platform.BindFeishu(t.Context(), in)
		require.Equal(t, "FEISHU_INVALID", kerr.Reason(err))
	}
	for _, forged := range []string{"", "forged"} {
		_, got := f.bind(t, gateOwnerAddr, forged, f.sealed)
		require.Equal(t, "FEISHU_TICKET_INVALID", got.reason)
	}
	// 前面的拒绝没有消耗机会。
	_, got := f.bind(t, gateOwnerAddr, ticket, f.seal(t, "wrong-password"))
	require.Equal(t, "账号或口令不对。还可以再试 4 次", got.message)
}

// TestFeishuBindLogs 绑定、解绑和各种拒绝的日志里没有账号、口令、凭据、姓名和飞书编号。
func TestFeishuBindLogs(t *testing.T) {
	f, p, out := newFeishuFixture(t), person(), captureLogs(t)
	ticket := f.bindPage(t, p)
	wrong := f.seal(t, "wrong-password")
	for range 5 {
		f.bind(t, gateOwnerAddr, ticket, wrong)
	}
	good := f.bindPage(t, p)
	signed, got := f.bind(t, gateOwnerAddr, good, f.sealed)
	require.Zero(t, got.code, got)
	// 拒绝记录写不进去时也只记类型。
	f.bind(t, gateOwnerAddr, f.bindPage(t, person()), f.sealed)
	_, err := f.platform.UnbindFeishu(gateContext(t, gateOwnerAddr, &gateCall{token: signed.Tokens.AccessToken}), &api.FeishuUnbindRequest{Password: f.sealed})
	require.NoError(t, err)
	checkLogs(t, out.String(), []string{"action=bind result=password left=4", "action=bind result=SIGNED_IN", "action=bind result=linked", "action=unbind-self result=OK"},
		[]string{ticket, good, f.sealed, f.secret, wrong, "wrong-password", "owner", p.Name, p.OpenID,
			signed.Tokens.AccessToken, signed.Tokens.RefreshToken, f.remote.Secret})
	// 业务记录同样不含登录名、姓名和飞书编号原文。
	for _, row := range f.db.HcmEvent.Query().Where(hcmevent.EventCodeHasPrefix("FEISHU_")).AllX(f.system(t)) {
		checkLogs(t, string(row.Details)+row.ObjectKey+row.ActorKey, nil, []string{"owner", p.Name, p.OpenID})
	}
}

// TestFeishuBindPanic 绑定处理中断时，请求里的口令和凭据不进日志。
func TestFeishuBindPanic(t *testing.T) {
	f, out := newFeishuFixture(t), captureLogs(t)
	ticket := f.bindPage(t, person())
	f.platform.auth = nil
	_, got := f.bind(t, gateOwnerAddr, ticket, f.sealed)
	require.Equal(t, "PLAT_UNAVAILABLE", got.reason)
	require.Contains(t, out.String(), "FEISHU_PANIC action=bind")
	require.NotContains(t, out.String(), f.sealed)
	require.NotContains(t, out.String(), ticket)
}

// TestFeishuBindRefusedWithoutRecord 拒绝记录写不进去时仍然拒绝，不会因此放行。
func TestFeishuBindRefusedWithoutRecord(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	other := f.db.User.Create().SetTenantID(f.config.TenantID).SetUsername("other").SetStatus("NORMAL").SaveX(f.system(t)).ID
	f.link(t, other, p.OpenID)
	// 飞书编号已属于同企业另一个账号时还拿到凭据，只可能来自并发，这里直接发放。
	page, err := f.platform.Feishu.Page(p.OpenID)
	require.NoError(t, err)
	f.db.HcmEvent.Use(failMutation)
	out := captureLogs(t)
	_, got := f.bind(t, gateOwnerAddr, page.Ticket, f.sealed)
	require.Equal(t, "FEISHU_ALREADY_BOUND", got.reason)
	require.Contains(t, out.String(), "FEISHU_RECORD_FAILED action=FEISHU_BIND_REFUSED")
	// 凭据同时作废。
	_, got = f.bind(t, gateOwnerAddr, page.Ticket, f.sealed)
	require.Equal(t, "FEISHU_TICKET_INVALID", got.reason)
}

// TestFeishuBindRecheck 锁内复核不通过时不写绑定也不留成功记录，解绑同样不生效。
func TestFeishuBindRecheck(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	refuse := func(context.Context, *ent.Tx) (feishu.Actor, error) {
		return feishu.Actor{}, identity.ErrUnauthenticated
	}
	links := f.platform.Feishu.Links
	_, err := links.Bind(t.Context(), feishu.Binding{OpenID: p.OpenID, UserID: f.userID, Verify: refuse})
	require.ErrorIs(t, err, identity.ErrUnauthenticated)
	_, found, err := links.Find(t.Context(), p.OpenID)
	require.NoError(t, err)
	require.False(t, found)
	f.link(t, f.userID, p.OpenID)
	// 已有绑定时，复核失败的解绑不改变它。
	require.ErrorIs(t, links.Unbind(t.Context(), f.userID, refuse), identity.ErrUnauthenticated)
	_, found, err = links.Find(t.Context(), p.OpenID)
	require.NoError(t, err)
	require.True(t, found)
	require.Zero(t, f.db.HcmEvent.Query().CountX(f.system(t)))
}
