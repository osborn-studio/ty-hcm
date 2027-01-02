// 用本机模拟服务覆盖两步外呼的正常、拒绝、超时和格式错误。
package feishu

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
)

// member 合成的本公司成员，编号每次随机。
func member() feishutest.Person {
	return feishutest.Person{OpenID: "ou_" + rand.Text(), TenantKey: feishutest.TenantKey, Name: "示例甲"}
}

// testConfig 与模拟服务一致的配置。
func testConfig(s *feishutest.Server) Config {
	return Config{AppID: feishutest.AppID, Secret: Secret(s.Secret), TenantKey: feishutest.TenantKey, TenantID: 7, PublicURL: feishutest.PublicURL}
}

// challengeFor 计算 S256 摘要。
func challengeFor(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// TestIdentifyClient 客户端方式按两条官方地址各请求一次，不带回调地址和 PKCE 原文。
func TestIdentifyClient(t *testing.T) {
	s, p := feishutest.New(t), member()
	got, err := New(nil, testConfig(s), s).Identify(t.Context(), Grant{Code: s.Issue(p)})
	require.NoError(t, err)
	require.Equal(t, Person{OpenID: p.OpenID, TenantKey: p.TenantKey, Name: p.Name}, got)
	require.Equal(t, []string{"POST https://accounts.feishu.cn/oauth/v3/token", "GET https://open.feishu.cn/open-apis/authen/v1/user_info"}, s.Calls())
	require.Equal(t, "authorization_code", s.Form().Get("grant_type"))
	require.False(t, s.Form().Has("redirect_uri"))
	require.False(t, s.Form().Has("code_verifier"))
}

// TestIdentifyBrowser 浏览器方式带上服务器自己拼的回调地址和 PKCE 原文。
func TestIdentifyBrowser(t *testing.T) {
	s, p, verifier := feishutest.New(t), member(), rand.Text()+rand.Text()
	l := New(nil, testConfig(s), s)
	code := s.IssueBrowser(t, p, l.client.authorizeURL("state", challengeFor(verifier)))
	got, err := l.Identify(t.Context(), Grant{Code: code, Verifier: verifier})
	require.NoError(t, err)
	require.Equal(t, p.OpenID, got.OpenID)
	require.Equal(t, "https://hr.example.com/feishu/callback", s.Form().Get("redirect_uri"))
}

// TestIdentifyRefused 飞书的错误码归成页面能处理的几类，没有列出的按故障处理。
func TestIdentifyRefused(t *testing.T) {
	for _, row := range []struct {
		step string // 哪一步返回错误。
		code string // 飞书错误码。
		want error  // 归类结果。
	}{
		{feishutest.StepToken, "20003", ErrCode}, {feishutest.StepToken, "20065", ErrCode}, {feishutest.StepToken, "20004", ErrCode},
		{feishutest.StepToken, "20024", ErrCode}, {feishutest.StepToken, "20010", ErrAccess}, {feishutest.StepToken, "20049", ErrProof},
		{feishutest.StepToken, "20071", ErrReply}, {feishutest.StepToken, "20002", ErrReply}, {feishutest.StepToken, "29999", ErrReply},
		{feishutest.StepPerson, "20021", ErrSuspended}, {feishutest.StepPerson, "20022", ErrSuspended}, {feishutest.StepPerson, "29999", ErrReply},
	} {
		s := feishutest.New(t)
		s.Replace(row.step, feishutest.Reply{Status: 400, Body: `{"code":` + row.code + `,"error":"synthetic"}`})
		got, err := New(nil, testConfig(s), s).Identify(t.Context(), Grant{Code: s.Issue(member())})
		require.ErrorIs(t, err, row.want, row.code)
		require.Zero(t, got)
		// 日志需要原始错误码排查，只带数字。
		require.ErrorContains(t, err, "code="+row.code)
	}
}

// TestIdentifyUsedCode 同一登录码第二次使用被拒绝，并且不自动重试。
func TestIdentifyUsedCode(t *testing.T) {
	s := feishutest.New(t)
	l, code := New(nil, testConfig(s), s), s.Issue(member())
	_, err := l.Identify(t.Context(), Grant{Code: code})
	require.NoError(t, err)
	_, err = l.Identify(t.Context(), Grant{Code: code})
	require.ErrorIs(t, err, ErrCode)
	require.Len(t, s.Calls(), 3)
}

// TestIdentifyTenant 企业编号必须逐字相同，大小写、空白和缺失都不放行。
func TestIdentifyTenant(t *testing.T) {
	for _, key := range []string{"tenant-example-b", strings.ToUpper(feishutest.TenantKey), feishutest.TenantKey + " ", feishutest.TenantKey + "x"} {
		s, p := feishutest.New(t), member()
		p.TenantKey = key
		got, err := New(nil, testConfig(s), s).Identify(t.Context(), Grant{Code: s.Issue(p)})
		require.ErrorIs(t, err, ErrTenant, key)
		// 只留企业编号供业务记录取摘要，不带出个人信息。
		require.Equal(t, Person{TenantKey: key}, got)
	}
}

// TestIdentifyBadReply 应答不完整、不是 JSON、过大或网关出错时都不当作登录成功。
func TestIdentifyBadReply(t *testing.T) {
	rows := map[string]feishutest.Reply{
		"不是 JSON": {Body: "<html>"}, "没有结果码": {Body: `{"access_token":"x","data":{"open_id":"ou_x","tenant_key":"tenant-example-a"}}`},
		"结果码为空": {Body: `{"code":null,"access_token":"x"}`}, "没有内容": {Body: `{"code":0}`}, "类型不对": {Body: `{"code":0,"access_token":1,"data":[]}`},
		"正文过大": {Body: `{"code":0,"access_token":"` + strings.Repeat("a", 70<<10) + `"}`}, "成功码配错误状态": {Status: 403, Body: `{"code":0,"access_token":"x"}`},
		// 只截断不看长度时，这种开头完整的正文会被当成正常应答。
		"完整内容后塞满空白": {Body: `{"code":0,"access_token":"x","data":{"open_id":"ou_x","tenant_key":"tenant-example-a"}}` + strings.Repeat(" ", 70<<10)},
		"空正文":       {Status: 204, Body: " "}, "编号含非法字符": {Body: `{"code":0,"access_token":"a b","data":{"open_id":"ou x","tenant_key":"tenant-example-a"}}`},
	}
	for name, reply := range rows {
		// 两步外呼都要挡住。
		for _, step := range []string{feishutest.StepToken, feishutest.StepPerson} {
			s := feishutest.New(t)
			s.Replace(step, reply)
			got, err := New(nil, testConfig(s), s).Identify(t.Context(), Grant{Code: s.Issue(member())})
			require.ErrorIs(t, err, ErrReply, name+step)
			require.Zero(t, got)
		}
	}
}

// TestIdentifyGateway 飞书网关故障归为连不上，可以稍后再试。
func TestIdentifyGateway(t *testing.T) {
	for _, step := range []string{feishutest.StepToken, feishutest.StepPerson} {
		s := feishutest.New(t)
		s.Replace(step, feishutest.Reply{Status: 502, Body: "<html>"})
		_, err := New(nil, testConfig(s), s).Identify(t.Context(), Grant{Code: s.Issue(member())})
		require.ErrorIs(t, err, ErrUnreachable, step)
	}
}

// TestIdentifyRedirect 跳转一律不跟随，密钥不会被带到其他地址。
func TestIdentifyRedirect(t *testing.T) {
	for _, status := range []int{301, 302, 307, 308} {
		s := feishutest.New(t)
		s.Replace(feishutest.StepToken, feishutest.Reply{Status: status, Location: "https://attacker.example.com/", Body: `{"code":0,"access_token":"x"}`})
		_, err := New(nil, testConfig(s), s).Identify(t.Context(), Grant{Code: s.Issue(member())})
		require.ErrorIs(t, err, ErrReply)
		require.Len(t, s.Calls(), 1)
	}
}

// TestIdentifyTimeout 每步各有时限，任何一步超时都返回连不上，换令牌不重试。
func TestIdentifyTimeout(t *testing.T) {
	for step, calls := range map[string]int{feishutest.StepToken: 1, feishutest.StepPerson: 2} {
		s := feishutest.New(t)
		s.Replace(step, feishutest.Reply{Delay: time.Minute})
		l := New(nil, testConfig(s), s)
		l.client.http.Timeout = 50 * time.Millisecond
		start := time.Now()
		_, err := l.Identify(t.Context(), Grant{Code: s.Issue(member())})
		require.ErrorIs(t, err, ErrUnreachable, step)
		require.Less(t, time.Since(start), 5*time.Second)
		require.Len(t, s.Calls(), calls)
	}
}

// TestIdentifyCancelled 浏览器已经离开时立即结束外呼。
func TestIdentifyCancelled(t *testing.T) {
	s := feishutest.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := New(nil, testConfig(s), s).Identify(ctx, Grant{Code: s.Issue(member())})
	require.ErrorIs(t, err, ErrUnreachable)
}

// TestIdentifyErrorSafe 错误文字会进日志，不得带出登录码、令牌、密钥、姓名和编号。
func TestIdentifyErrorSafe(t *testing.T) {
	s, p := feishutest.New(t), member()
	code := s.Issue(p)
	leak := `{"code":29999,"error_description":"` + code + s.Secret + p.Name + p.OpenID + `"}`
	for _, step := range []string{feishutest.StepToken, feishutest.StepPerson} {
		s.Replace(step, feishutest.Reply{Status: 400, Body: leak})
		_, err := New(nil, testConfig(s), s).Identify(t.Context(), Grant{Code: code})
		for _, secret := range []string{code, s.Secret, p.Name, p.OpenID} {
			require.NotContains(t, err.Error(), secret)
		}
	}
}

// TestTransportFixed 正式装配每次 3 秒、不读代理环境变量、不复用连接，因此不会被标准库自动重发。
func TestTransportFixed(t *testing.T) {
	l := New(nil, testConfig(feishutest.New(t)), nil)
	require.Equal(t, 3*time.Second, l.client.http.Timeout)
	rt, ok := l.client.http.Transport.(*http.Transport)
	require.True(t, ok)
	require.Nil(t, rt.Proxy)
	require.True(t, rt.DisableKeepAlives)
	require.False(t, rt.TLSClientConfig != nil && rt.TLSClientConfig.InsecureSkipVerify)
}
