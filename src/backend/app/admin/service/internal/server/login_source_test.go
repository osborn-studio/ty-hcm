// 从真实路由核对来源判定、重试应答头和激活入口，账号表为空，不需要外部数据库。
package server_test

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	// 使用与应用相同的数据模型和装配入口。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/app/admin/service/internal/throttle"
	_ "modernc.org/sqlite"
)

// 合成的代理与来访者地址，均为文档保留地址。
const (
	sourceProxies = "192.0.2.0/28"
	sourceGateway = "192.0.2.1"
	sourceSite    = "192.0.2.2"
	sourceClient  = "203.0.113.9"
	sourceOther   = "203.0.113.10"
)

// sourceRequest 一次免登录请求。
type sourceRequest struct {
	path    string // 接口路径，不含前缀。
	remote  string // 直接来访者，不含端口。
	forward string // 转发头，空值不发送。
	body    object // 请求内容。
}

// sourceHTTP 以指定运行模式和代理网段启动真实路由。
func sourceHTTP(t *testing.T, mode directory.Mode, trusted string) http.Handler {
	t.Helper()
	conn, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(1)")
	require.NoError(t, err)
	// 单连接避免内存库在连接间分离。
	conn.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, conn))))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	auth := identity.New(client, rand.Text()[:16])
	svc := service.NewPlatform(auth, nil, nil, service.Management{Directory: directory.NewWithMode(client, auth, mode)})
	srv := server.NewHTTP(svc)
	// 与正式启动相同，代理网段在路由建立之后写入。
	svc.TrustedProxies, err = throttle.ParseProxies(trusted)
	require.NoError(t, err)
	return srv
}

// send 提交一次请求，返回状态、重试秒数和原因码。
func (q sourceRequest) send(t *testing.T, h http.Handler) (int, string, string) {
	t.Helper()
	data, err := json.Marshal(q.body)
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodPost, "/admin/v1/"+q.path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = q.remote + ":4000"
	if q.forward != "" {
		r.Header.Set("X-Forwarded-For", q.forward)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	// 只读取原因码，成功应答没有该字段。
	var out struct {
		Reason string `json:"reason"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return w.Code, w.Header().Get("Retry-After"), out.Reason
}

// guess 构造一次不存在账号的登录。
func guess(name, remote, forward string) sourceRequest {
	return sourceRequest{path: "login", remote: remote, forward: forward,
		body: object{"username": name, "password": "bad", "grant_type": "password"}}
}

// spend 从同一真实来源换账号登录三百次，转发头可以逐次变化。
func spend(t *testing.T, h http.Handler, remote string, forward func(int) string) {
	t.Helper()
	for i := range 300 {
		code, _, reason := guess("guess-"+strconv.Itoa(i), remote, forward(i)).send(t, h)
		require.Equal(t, 401, code, reason)
	}
}

// requireRetry 受限应答须为 429，并带窗口以内的正整数秒数。
func requireRetry(t *testing.T, h http.Handler, q sourceRequest, reason string, most int) {
	t.Helper()
	code, retry, got := q.send(t, h)
	require.Equal(t, 429, code)
	require.Equal(t, reason, got)
	seconds, err := strconv.Atoi(retry)
	require.NoError(t, err)
	require.GreaterOrEqual(t, seconds, 1)
	require.LessOrEqual(t, seconds, most)
}

// TestLoginForgedSourceHTTP T6 直接来访者不是代理时，逐次更换转发头也绕不过来源限制。
func TestLoginForgedSourceHTTP(t *testing.T) {
	for _, trusted := range []string{"", sourceProxies} {
		h := sourceHTTP(t, directory.LegacyMode, trusted)
		forged := func(i int) string { return fmt.Sprintf("198.51.100.%d", i%250+1) }
		spend(t, h, sourceClient, forged)
		requireRetry(t, h, guess("guess-next", sourceClient, "198.51.100.251"), "LOGIN_TOO_FREQUENT", 60)
	}
}

// TestLoginProxySourceHTTP T4、T6 一层和两层代理后按真实地址分别计数，最左伪造值不被采用。
func TestLoginProxySourceHTTP(t *testing.T) {
	for remote, tail := range map[string]string{sourceGateway: "", sourceSite: ", " + sourceGateway} {
		h := sourceHTTP(t, directory.LegacyMode, sourceProxies)
		forged := func(i int) string { return fmt.Sprintf("198.51.100.%d, %s%s", i%250+1, sourceClient, tail) }
		spend(t, h, remote, forged)
		requireRetry(t, h, guess("guess-next", remote, sourceClient+tail), "LOGIN_TOO_FREQUENT", 60)
		// 同一代理后的其他人不受影响。
		code, _, _ := guess("guess-next", remote, sourceOther+tail).send(t, h)
		require.Equal(t, 401, code)
	}
}

// TestLoginLocalSourceHTTP 未配置代理且由本机转发时，来源合计不误伤全员，账号限制照常。
func TestLoginLocalSourceHTTP(t *testing.T) {
	h := sourceHTTP(t, directory.LegacyMode, "")
	spend(t, h, "127.0.0.1", func(int) string { return sourceClient })
	// 第三百零一次仍按普通登录处理。
	code, _, _ := guess("colleague", "127.0.0.1", sourceOther).send(t, h)
	require.Equal(t, 401, code)
	for range 10 {
		code, _, _ = guess("owner", "127.0.0.1", "").send(t, h)
		require.Equal(t, 401, code)
	}
	requireRetry(t, h, guess("owner", "127.0.0.1", ""), "LOGIN_TOO_FREQUENT", 900)
}

// TestSessionRoutesHTTP T9 来源受限后，其他接口仍按原规则处理，不返回 429。
func TestSessionRoutesHTTP(t *testing.T) {
	h := sourceHTTP(t, directory.LegacyMode, "")
	spend(t, h, sourceClient, func(int) string { return "" })
	requireRetry(t, h, sourceRequest{path: "refresh-token", remote: sourceClient,
		body: object{"refresh_token": "any", "grant_type": "refresh_token"}}, "LOGIN_TOO_FREQUENT", 60)
	for _, path := range []string{"me", "perm-codes", "routes"} {
		r := httptest.NewRequest(http.MethodGet, "/admin/v1/"+path, nil)
		r.RemoteAddr = sourceClient + ":4000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, 401, w.Code, path)
	}
}

// TestActivationRetryHTTP 激活入口经过人事应答外层后仍带重试秒数。
func TestActivationRetryHTTP(t *testing.T) {
	h := sourceHTTP(t, directory.BooksMode, sourceProxies)
	q := sourceRequest{path: activationConsumePath, remote: sourceGateway, forward: sourceClient}
	for range 10 {
		q.body = object{"issueNo": "7", "token": rand.Text(), "password": "bad", "requestId": rand.Text()}
		code, _, reason := q.send(t, h)
		require.Equal(t, 403, code, reason)
	}
	requireRetry(t, h, q, "PER_BUSY", 900)
}
