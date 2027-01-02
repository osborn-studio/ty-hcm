// 飞书登录的开关、签发、沿用、拒绝、限速和日志，全部使用本机模拟飞书。
package service

import (
	"crypto/rand"
	"errors"
	"testing"
	"time"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	// 绑定数据直接写入内存库，飞书由本机替身应答。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
)

// TestFeishuDisabled 没有开启时只有状态可读，其余拒绝，口令登录照常。
func TestFeishuDisabled(t *testing.T) {
	f := newFeishuFixture(t)
	f.platform.Feishu = nil
	status, err := f.platform.ReadFeishuStatus(t.Context(), &api.Empty{})
	require.NoError(t, err)
	require.False(t, status.Enabled)
	require.Empty(t, status.AppId)
	_, err = f.platform.BeginFeishu(t.Context(), &api.FeishuBeginRequest{Mode: feishu.ModeClient})
	require.Equal(t, "FEISHU_DISABLED", kerr.Reason(err))
	_, err = f.platform.LoginFeishu(t.Context(), &api.FeishuLoginRequest{Code: "x", State: "x"})
	require.Equal(t, "FEISHU_DISABLED", kerr.Reason(err))
	require.EqualValues(t, 403, kerr.Code(err))
	// 关闭飞书不改变口令登录。
	out, got := f.login(t, gateOwnerAddr, "owner", f.sealed)
	require.Zero(t, got.code)
	require.NotEmpty(t, out.AccessToken)
	require.Empty(t, f.remote.Calls())
}

// TestFeishuStatus 开启后返回应用编号，不返回其他配置。
func TestFeishuStatus(t *testing.T) {
	f := newFeishuFixture(t)
	status, err := f.platform.ReadFeishuStatus(t.Context(), &api.Empty{})
	require.NoError(t, err)
	require.True(t, status.Enabled)
	require.Equal(t, feishutest.AppID, status.AppId)
}

// TestFeishuSignIn 已绑定的人直接登录，身份与口令登录完全相同。
func TestFeishuSignIn(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	f.link(t, f.userID, p.OpenID)
	out, got := f.open(t, p, "")
	require.Zero(t, got.code, got)
	require.Equal(t, "SIGNED_IN", out.Outcome)
	require.Nil(t, out.BindPage)
	byPassword, _ := f.login(t, gateOwnerAddr, "owner", f.sealed)
	// 两种令牌读到的本人资料一致。
	want, err := f.platform.Me(gateContext(t, "", &gateCall{token: byPassword.AccessToken}), &api.Empty{})
	require.NoError(t, err)
	mine, err := f.platform.Me(gateContext(t, "", &gateCall{token: out.Tokens.AccessToken}), &api.Empty{})
	require.NoError(t, err)
	require.Equal(t, want.String(), mine.String())
}

// TestFeishuBrowserSignIn 浏览器方式按授权地址取得登录码后登录。
func TestFeishuBrowserSignIn(t *testing.T) {
	f, p, verifier := newFeishuFixture(t), person(), rand.Text()+rand.Text()
	f.link(t, f.userID, p.OpenID)
	begun, err := f.platform.BeginFeishu(t.Context(), &api.FeishuBeginRequest{Mode: feishu.ModeBrowser, CodeChallenge: s256(verifier)})
	require.NoError(t, err)
	require.EqualValues(t, 600, begun.ExpiresIn)
	code := f.remote.IssueBrowser(t, p, begun.AuthorizeUrl)
	out, err := f.platform.LoginFeishu(t.Context(), &api.FeishuLoginRequest{Code: code, State: begun.State, CodeVerifier: verifier})
	require.NoError(t, err)
	require.Equal(t, "SIGNED_IN", out.Outcome)
}

// TestFeishuKept 同一人带着有效令牌再次打开时沿用，旧令牌不失效；换人时重新签发。
func TestFeishuKept(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	f.link(t, f.userID, p.OpenID)
	held, _ := f.login(t, gateOwnerAddr, "owner", f.sealed)
	out, got := f.open(t, p, held.AccessToken)
	require.Zero(t, got.code)
	require.Equal(t, "KEPT", out.Outcome)
	require.Nil(t, out.Tokens)
	_, err := f.platform.Me(gateContext(t, "", &gateCall{token: held.AccessToken}), &api.Empty{})
	require.NoError(t, err)
	// 手里是另一个人的令牌，或令牌已经失效，都不能沿用。
	other := f.account(t, "other")
	stranger, _ := f.login(t, gateOwnerAddr, "other", f.seal(t, other))
	for _, token := range []string{stranger.AccessToken, held.RefreshToken, "expired"} {
		out, got = f.open(t, p, token)
		require.Zero(t, got.code)
		require.Equal(t, "SIGNED_IN", out.Outcome)
	}
}

// TestFeishuUnbound 没有绑定时只给绑定页，不登录、不建记录，也不按姓名匹配。
func TestFeishuUnbound(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	// 飞书姓名与账号显示名相同也不能当作同一个人。
	p.Name = "测试人员"
	before := f.db.UserCredential.Query().CountX(f.system(t))
	out, got := f.open(t, p, "")
	require.Zero(t, got.code)
	require.Equal(t, "BIND_REQUIRED", out.Outcome)
	require.Nil(t, out.Tokens)
	require.Equal(t, p.Name, out.BindPage.DisplayName)
	require.Len(t, out.BindPage.Ticket, 43)
	require.EqualValues(t, 300, out.BindPage.ExpiresIn)
	require.EqualValues(t, 5, out.BindPage.Attempts)
	require.Equal(t, before, f.db.UserCredential.Query().CountX(f.system(t)))
}

// foreignLinks 把一条有效绑定改成不能使用的样子。
var foreignLinks = map[string]func(*ent.UserCredentialUpdateOne){
	"其他应用":   func(u *ent.UserCredentialUpdateOne) { u.SetProvider("feishu-000000000000") },
	"已停用":    func(u *ent.UserCredentialUpdateOne) { u.SetStatus("DISABLED") },
	"已删除":    func(u *ent.UserCredentialUpdateOne) { u.SetDeletedAt(time.Now()) },
	"不是统一登录": func(u *ent.UserCredentialUpdateOne) { u.SetIdentityType("SOCIAL_OAUTH") },
}

// TestFeishuForeignLinks 其他应用、已停用或已删除的记录都不能登录。
func TestFeishuForeignLinks(t *testing.T) {
	for name, change := range foreignLinks {
		f, p := newFeishuFixture(t), person()
		update := f.db.UserCredential.UpdateOneID(f.link(t, f.userID, p.OpenID))
		change(update)
		update.ExecX(f.system(t))
		out, got := f.open(t, p, "")
		require.Zero(t, got.code, name)
		require.Equal(t, "BIND_REQUIRED", out.Outcome, name)
	}
}

// TestFeishuRefusals 每种意外情况的原因码和页面文字与设计第 4 节一致。
func TestFeishuRefusals(t *testing.T) {
	const expired, unreachable = "登录已过期，请重新打开", "暂时连不上飞书，请稍后再试，或用账号口令登录"
	for code, want := range map[string]gateAnswer{
		"20003": {code: 403, reason: "FEISHU_CODE_EXPIRED", message: expired}, "20065": {code: 403, reason: "FEISHU_CODE_EXPIRED", message: expired},
		"20004": {code: 403, reason: "FEISHU_CODE_EXPIRED", message: expired}, "20024": {code: 403, reason: "FEISHU_CODE_EXPIRED", message: expired},
		"20049": {code: 403, reason: "FEISHU_STATE_INVALID", message: "这次登录无法确认，请回到登录页重新开始"},
		"20010": {code: 403, reason: "FEISHU_NO_ACCESS", message: "你还没有使用这个应用的权限，请联系管理员"},
		"20021": {code: 403, reason: "FEISHU_USER_SUSPENDED", message: "飞书账号现在不能使用，请联系管理员"},
		"20022": {code: 403, reason: "FEISHU_USER_SUSPENDED", message: "飞书账号现在不能使用，请联系管理员"},
		// 其余官方错误码都按连不上处理。
		"20071": {code: 503, reason: "FEISHU_UNAVAILABLE", message: unreachable},
	} {
		f, p := newFeishuFixture(t), person()
		f.link(t, f.userID, p.OpenID)
		f.remote.Replace(feishutest.StepToken, feishutest.Reply{Status: 400, Body: `{"code":` + code + `}`})
		out, got := f.open(t, p, "")
		require.Nil(t, out)
		require.Equal(t, want, got, code)
	}
}

// TestFeishuTenantMismatch 其他企业的人即使编号已绑定也拒绝，并且不进绑定页。
func TestFeishuTenantMismatch(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	f.link(t, f.userID, p.OpenID)
	p.TenantKey = "tenant-example-b"
	out, got := f.open(t, p, "")
	require.Nil(t, out)
	require.Equal(t, gateAnswer{code: 403, reason: "FEISHU_TENANT_MISMATCH", message: "这个应用只供本公司使用。请切换到公司的飞书账号"}, got)
}

// TestFeishuAccountUnavailable 已绑定的 HR 账号停用后不能从飞书进入。
func TestFeishuAccountUnavailable(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	f.link(t, f.userID, p.OpenID)
	f.db.User.Update().Where(user.ID(f.userID)).SetStatus("DISABLED").ExecX(f.system(t))
	_, got := f.open(t, p, "")
	require.Equal(t, gateAnswer{code: 403, reason: "FEISHU_ACCOUNT_UNAVAILABLE", message: "这个账号现在不能使用，请联系 HR"}, got)
}

// TestFeishuStateFirst 校验值不对、用过或换了浏览器时，不向飞书发任何请求。
func TestFeishuStateFirst(t *testing.T) {
	f, p, verifier := newFeishuFixture(t), person(), rand.Text()+rand.Text()
	begun, err := f.platform.BeginFeishu(t.Context(), &api.FeishuBeginRequest{Mode: feishu.ModeBrowser, CodeChallenge: s256(verifier)})
	require.NoError(t, err)
	for _, in := range []*api.FeishuLoginRequest{{State: ""}, {State: "forged"}, {State: f.begin(t), CodeVerifier: verifier},
		{State: begun.State, CodeVerifier: verifier + "A"}, {State: begun.State, CodeVerifier: verifier}} {
		in.Code = f.remote.Issue(p)
		_, err = f.platform.LoginFeishu(t.Context(), in)
		require.Equal(t, "FEISHU_STATE_INVALID", kerr.Reason(err))
	}
	require.Empty(t, f.remote.Calls())
}

// TestFeishuInvalidInput 空值、超长和不认识的方式直接拒绝，空请求不会中断服务。
func TestFeishuInvalidInput(t *testing.T) {
	f := newFeishuFixture(t)
	long := string(make([]byte, 1025))
	for _, in := range []*api.FeishuLoginRequest{nil, {}, {State: "x"}, {Code: long, State: "x"}, {Code: "x", State: "x", CodeVerifier: long}} {
		_, err := f.platform.LoginFeishu(t.Context(), in)
		require.Equal(t, "FEISHU_INVALID", kerr.Reason(err))
	}
	for _, in := range []*api.FeishuBeginRequest{nil, {}, {Mode: "OTHER"}, {Mode: feishu.ModeBrowser}} {
		_, err := f.platform.BeginFeishu(t.Context(), in)
		require.Equal(t, "FEISHU_INVALID", kerr.Reason(err))
	}
}

// TestFeishuUnreachable 飞书没有应答时约 3 秒返回连不上，期间口令登录不受影响。
func TestFeishuUnreachable(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	f.remote.Replace(feishutest.StepToken, feishutest.Reply{Delay: time.Minute})
	start, done := time.Now(), make(chan gateAnswer, 1)
	in := &api.FeishuLoginRequest{Code: f.remote.Issue(p), State: f.begin(t)}
	go func() {
		_, err := f.platform.LoginFeishu(gateContext(t, gateOwnerAddr, &gateCall{}), in)
		done <- answer(err, &gateCall{})
	}()
	// 等到外呼真正发出后再登录，证明两者互不等待。
	require.Eventually(t, func() bool { return len(f.remote.Calls()) == 1 }, 2*time.Second, time.Millisecond)
	_, byPassword := f.login(t, gateOwnerAddr, "owner", f.sealed)
	require.Zero(t, byPassword.code)
	require.Less(t, time.Since(start), 2*time.Second)
	got := <-done
	require.Equal(t, gateAnswer{code: 503, reason: "FEISHU_UNAVAILABLE", message: "暂时连不上飞书，请稍后再试，或用账号口令登录"}, got)
	require.Less(t, time.Since(start), 5*time.Second)
	require.Len(t, f.remote.Calls(), 1)
}

// TestFeishuThrottle 飞书入口与口令登录共用来源合计，换入口不能多试。
func TestFeishuThrottle(t *testing.T) {
	f := newFeishuFixture(t)
	for range 300 {
		f.begin(t)
	}
	call := &gateCall{}
	_, err := f.platform.BeginFeishu(gateContext(t, gateOwnerAddr, call), &api.FeishuBeginRequest{Mode: feishu.ModeClient})
	require.Equal(t, gateAnswer{code: 429, reason: "LOGIN_TOO_FREQUENT", message: "登录太频繁，请稍后再试", retry: "60"}, answer(err, call))
	_, err = f.platform.LoginFeishu(gateContext(t, gateOwnerAddr, call), &api.FeishuLoginRequest{Code: "x", State: "x"})
	require.EqualValues(t, 429, kerr.Code(err))
	_, got := f.login(t, gateOwnerAddr, "owner", f.sealed)
	require.EqualValues(t, 429, got.code)
	// 其他来源不受影响。
	_, err = f.platform.BeginFeishu(gateContext(t, gateOtherAddr, call), &api.FeishuBeginRequest{Mode: feishu.ModeClient})
	require.NoError(t, err)
}

// TestFeishuBusy 校验值存满后拒绝新的飞书登录，口令登录照常。
func TestFeishuBusy(t *testing.T) {
	f := newFeishuFixture(t)
	for range 5000 {
		_, err := f.platform.Feishu.Begin(feishu.ModeClient, "")
		require.NoError(t, err)
	}
	_, err := f.platform.BeginFeishu(t.Context(), &api.FeishuBeginRequest{Mode: feishu.ModeClient})
	require.Equal(t, "FEISHU_BUSY", kerr.Reason(err))
	_, got := f.login(t, gateOwnerAddr, "owner", f.sealed)
	require.Zero(t, got.code)
}

// TestFeishuDatabaseDown 数据库故障不能说成没有绑定或账号停用。
func TestFeishuDatabaseDown(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	f.link(t, f.userID, p.OpenID)
	state := f.begin(t)
	f.broken.Store(true)
	_, err := f.platform.LoginFeishu(t.Context(), &api.FeishuLoginRequest{Code: f.remote.Issue(p), State: state})
	require.Equal(t, "PLAT_UNAVAILABLE", kerr.Reason(err))
}

// TestFeishuLogs 走遍成功、沿用、去绑定和各种拒绝后，日志里搜不到任何机密和个人信息。
func TestFeishuLogs(t *testing.T) {
	f, p, out := newFeishuFixture(t), person(), captureLogs(t)
	begun := f.begin(t)
	code := f.remote.Issue(p)
	first, err := f.platform.LoginFeishu(t.Context(), &api.FeishuLoginRequest{Code: code, State: begun})
	require.NoError(t, err)
	f.link(t, f.userID, p.OpenID)
	signed, _ := f.open(t, p, "")
	f.open(t, p, signed.Tokens.AccessToken)
	// 拒绝和故障路径最容易把原文带进错误文字。
	_, err = f.platform.LoginFeishu(t.Context(), &api.FeishuLoginRequest{Code: code, State: f.begin(t)})
	require.Equal(t, "FEISHU_CODE_EXPIRED", kerr.Reason(err))
	f.open(t, feishutest.Person{OpenID: p.OpenID, TenantKey: "tenant-example-b", Name: p.Name}, "")
	f.remote.Replace(feishutest.StepPerson, feishutest.Reply{Status: 400, Body: `{"code":20021,"msg":"` + p.Name + p.OpenID + `"}`})
	f.open(t, p, "")
	f.broken.Store(true)
	f.remote.Replace(feishutest.StepPerson, feishutest.Reply{})
	f.open(t, p, "")
	checkLogs(t, out.String(), []string{"action=login result=BIND_REQUIRED", "result=SIGNED_IN", "result=KEPT", "kind=code code=20065", "result=tenant", "code=20021"},
		[]string{code, begun, first.BindPage.Ticket, signed.Tokens.AccessToken, signed.Tokens.RefreshToken, f.remote.Secret,
			p.Name, p.OpenID, p.TenantKey, "tenant-example-b", "owner", "token-", "code-"})
}

// checkLogs 固定字段必须出现，证明捕获有效；机密和个人信息一个都不能出现。
func checkLogs(t *testing.T, text string, wants, secrets []string) {
	t.Helper()
	for _, want := range wants {
		require.Contains(t, text, want)
	}
	for _, secret := range secrets {
		require.NotContains(t, text, secret)
	}
}

// TestFeishuPanicContained 处理中断时只返回通用故障，并且不让异常到达会打印请求的框架。
func TestFeishuPanicContained(t *testing.T) {
	f, p, out := newFeishuFixture(t), person(), captureLogs(t)
	f.platform.Feishu = feishu.New(nil, f.config, f.remote)
	begun, err := f.platform.Feishu.Begin(feishu.ModeClient, "")
	require.NoError(t, err)
	code := f.remote.Issue(p)
	reply, err := f.platform.LoginFeishu(t.Context(), &api.FeishuLoginRequest{Code: code, State: begun.State})
	require.Nil(t, reply)
	require.Equal(t, "PLAT_UNAVAILABLE", kerr.Reason(err))
	require.Contains(t, out.String(), "FEISHU_PANIC action=login")
	require.NotContains(t, out.String(), code)
	require.NotContains(t, out.String(), p.OpenID)
}

// TestFeishuCause 没有列出的错误只记类型，不记内容。
func TestFeishuCause(t *testing.T) {
	require.Equal(t, "*errors.errorString", feishuCause(errors.New("synthetic-secret")))
}

// TestFeishuLinkQuery 用例写入的绑定与产品查询条件一致，避免前面的拒绝用例因写错数据而误通过。
func TestFeishuLinkQuery(t *testing.T) {
	f, p := newFeishuFixture(t), person()
	id := f.link(t, f.userID, p.OpenID)
	link, found, err := f.platform.Feishu.Links.Find(t.Context(), p.OpenID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, feishu.Link{ID: id, UserID: f.userID}, link)
	require.Equal(t, 1, f.db.UserCredential.Query().Where(usercredential.ProviderNotNil()).CountX(f.system(t)))
}
