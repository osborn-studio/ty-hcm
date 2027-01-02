// 来源判定只用文档保留地址，覆盖伪造、多层代理和不同写法。
package throttle

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
)

// proxyRange 合成的代理网段，网关为 .1，站点容器为 .2。
const proxyRange = "192.0.2.0/28, 2001:db8:ffff::/64"

// sourceCase 一次来源判定的输入和期望，期望为空表示取不到。
type sourceCase struct {
	name    string   // 场景。
	remote  string   // 直接来访者。
	headers []string // 依次出现的同名转发头。
	want    string   // 期望地址。
}

// request 构造只含直接来访者和转发头的请求。
func (c sourceCase) request() *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr = c.remote
	for _, value := range c.headers {
		r.Header.Add("X-Forwarded-For", value)
	}
	return r
}

// proxies 解析合成代理网段。
func proxies(t *testing.T) []netip.Prefix {
	t.Helper()
	out, err := ParseProxies(proxyRange)
	require.NoError(t, err)
	return out
}

// checkSources 逐例核对判定结果。
func checkSources(t *testing.T, cases []sourceCase, resolve func(*http.Request) (netip.Addr, bool)) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := resolve(c.request())
			require.Equal(t, c.want != "", ok)
			if ok {
				require.Equal(t, c.want, got.String())
			}
		})
	}
}

// TestResolveProxies 一层和两层代理都取到真实地址，伪造的最左值不被采用。
func TestResolveProxies(t *testing.T) {
	trusted := proxies(t)
	checkSources(t, []sourceCase{
		{"直接来访者不可信", "203.0.113.9:4000", []string{"198.51.100.66"}, "203.0.113.9"},
		{"一层代理", "192.0.2.1:4000", []string{"203.0.113.9"}, "203.0.113.9"},
		{"两层代理", "192.0.2.2:4000", []string{"203.0.113.9, 192.0.2.1"}, "203.0.113.9"},
		{"一层代理时最左伪造", "192.0.2.1:4000", []string{"198.51.100.66, 203.0.113.9"}, "203.0.113.9"},
		{"两层代理时最左伪造", "192.0.2.2:4000", []string{"198.51.100.66, 203.0.113.9, 192.0.2.1"}, "203.0.113.9"},
		{"伪造成代理地址", "192.0.2.2:4000", []string{"192.0.2.3, 203.0.113.9, 192.0.2.1"}, "203.0.113.9"},
		{"多个同名头", "192.0.2.2:4000", []string{"198.51.100.66", "203.0.113.9", "192.0.2.1"}, "203.0.113.9"},
		{"全部可信", "192.0.2.2:4000", []string{"192.0.2.3, 192.0.2.1"}, "192.0.2.3"},
		{"代理没有写头", "192.0.2.1:4000", nil, "192.0.2.1"},
	}, func(r *http.Request) (netip.Addr, bool) { return Resolve(r, trusted) })
}

// TestResolveFormats 乱码、空值、IPv6 和映射地址都有确定结果。
func TestResolveFormats(t *testing.T) {
	trusted := proxies(t)
	checkSources(t, []sourceCase{
		{"左侧乱码", "192.0.2.1:4000", []string{"not-an-address, 203.0.113.9"}, "203.0.113.9"},
		{"右侧乱码", "192.0.2.1:4000", []string{"203.0.113.9, not-an-address"}, ""},
		{"空段", "192.0.2.2:4000", []string{"203.0.113.9, , 192.0.2.1,", ""}, "203.0.113.9"},
		{"IPv6 来访者", "192.0.2.1:4000", []string{"2001:db8:1::9"}, "2001:db8:1::9"},
		{"IPv6 代理", "[2001:db8:ffff::1]:4000", []string{"2001:db8:1::9"}, "2001:db8:1::9"},
		{"映射的来访者", "192.0.2.1:4000", []string{"::ffff:203.0.113.9"}, "203.0.113.9"},
		{"映射的代理", "[::ffff:192.0.2.1]:4000", []string{"203.0.113.9"}, "203.0.113.9"},
		{"带区域的直接地址", "[fe80::1%eth0]:4000", nil, "fe80::1"},
		{"没有连接地址", "", []string{"203.0.113.9"}, ""},
	}, func(r *http.Request) (netip.Addr, bool) { return Resolve(r, trusted) })
}

// TestResolveUnset 没有配置代理时不读任何转发头。
func TestResolveUnset(t *testing.T) {
	checkSources(t, []sourceCase{
		{"外部地址", "203.0.113.9:4000", []string{"198.51.100.66"}, "203.0.113.9"},
		{"本机地址", "127.0.0.1:4000", []string{"198.51.100.66"}, "127.0.0.1"},
	}, func(r *http.Request) (netip.Addr, bool) { return Resolve(r, nil) })
}

// TestIdentify 本机和代理自己的地址代表不了某个人，不能拿来计数。
func TestIdentify(t *testing.T) {
	trusted, err := ParseProxies("127.0.0.1/32, " + proxyRange)
	require.NoError(t, err)
	checkSources(t, []sourceCase{
		{"本机网关写了头", "127.0.0.1:4000", []string{"203.0.113.9"}, "203.0.113.9"},
		{"本机网关没写头", "127.0.0.1:4000", nil, ""},
		{"内层代理丢了真实地址", "192.0.2.2:4000", []string{"192.0.2.1"}, ""},
		{"IPv6 本机", "[::1]:4000", nil, ""},
	}, func(r *http.Request) (netip.Addr, bool) { return Identify(r, trusted) })
	// 未配置代理时，本机连接同样不能计数。
	checkSources(t, []sourceCase{
		{"未配置的本机", "127.0.0.1:4000", []string{"203.0.113.9"}, ""},
		{"未配置的外部", "203.0.113.9:4000", []string{"198.51.100.66"}, "203.0.113.9"},
	}, func(r *http.Request) (netip.Addr, bool) { return Identify(r, nil) })
}

// TestParseProxies 空值不信任任何代理，写错或放开全部地址时拒绝。
func TestParseProxies(t *testing.T) {
	for _, raw := range []string{"", "  "} {
		out, err := ParseProxies(raw)
		require.NoError(t, err)
		require.Empty(t, out)
	}
	out, err := ParseProxies(" 192.0.2.1/32 ,2001:db8::/64, ::ffff:198.51.100.0/120")
	require.NoError(t, err)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32"), netip.MustParsePrefix("2001:db8::/64"), netip.MustParsePrefix("198.51.100.0/24")}, out)
	for _, raw := range []string{"0.0.0.0/0", "::/0", "::ffff:0:0/96", "192.0.2.0/24,0.0.0.0/0", "192.0.2.0/24,", "192.0.2.1", "gateway"} {
		_, err = ParseProxies(raw)
		require.ErrorIs(t, err, errProxies, raw)
	}
}

// TestContextAddr 没有放入或放入无效地址时视为取不到来源。
func TestContextAddr(t *testing.T) {
	_, ok := From(t.Context())
	require.False(t, ok)
	_, ok = From(With(t.Context(), netip.Addr{}))
	require.False(t, ok)
	got, ok := From(With(t.Context(), netip.MustParseAddr("203.0.113.9")))
	require.True(t, ok)
	require.Equal(t, "203.0.113.9", got.String())
}
