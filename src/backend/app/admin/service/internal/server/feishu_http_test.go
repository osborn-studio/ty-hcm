// 从真实路由核对飞书接口的路径、字段名、开关和异常隔离，账号表为空，不需要外部数据库。
package server_test

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	klog "github.com/go-kratos/kratos/v2/log"
	"github.com/stretchr/testify/require"
	// 使用与应用相同的数据模型和装配入口。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	_ "modernc.org/sqlite"
)

// feishuRoutes 一份真实路由及可以开关飞书登录的平台。
type feishuRoutes struct {
	http     http.Handler
	platform *service.Platform
	remote   *feishutest.Server
	client   *ent.Client
}

// newFeishuRoutes 与正式启动相同，先建路由，之后才写入飞书配置。
func newFeishuRoutes(t *testing.T, mode directory.Mode) *feishuRoutes {
	t.Helper()
	conn, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(1)")
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, conn))))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	auth := identity.New(client, rand.Text()[:16])
	svc := service.NewPlatform(auth, nil, nil, service.Management{Directory: directory.NewWithMode(client, auth, mode)})
	return &feishuRoutes{http: server.NewHTTP(svc), platform: svc, remote: feishutest.New(t), client: client}
}

// enable 写入一份合成配置。
func (f *feishuRoutes) enable(client *ent.Client) {
	f.platform.Feishu = feishu.New(client, feishu.Config{AppID: feishutest.AppID, Secret: feishu.Secret(f.remote.Secret),
		TenantKey: feishutest.TenantKey, TenantID: 7, PublicURL: feishutest.PublicURL}, f.remote)
}

// send 提交一次请求，内容为空时使用 GET。
func (f *feishuRoutes) send(t *testing.T, path string, body object) (int, object) {
	t.Helper()
	method, data := http.MethodGet, []byte(nil)
	if body != nil {
		method = http.MethodPost
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		data = raw
	}
	r := httptest.NewRequest(method, "/admin/v1/"+path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.http.ServeHTTP(w, r)
	// 令牌和凭据都不允许被中间环节缓存。
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	out := object{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return w.Code, out
}

// TestFeishuRoutesHTTP 每种运行模式都按开关处理，返回字段与接口定义一致。
func TestFeishuRoutesHTTP(t *testing.T) {
	for _, mode := range []directory.Mode{directory.LegacyMode, directory.DirectoryMode, directory.WorkspaceMode, directory.BooksMode} {
		f := newFeishuRoutes(t, mode)
		code, out := f.send(t, "feishu/status", nil)
		require.Equal(t, 200, code)
		require.Equal(t, object{"enabled": false, "appId": ""}, out)
		// 关闭时其余接口全部拒绝。
		for _, path := range []string{"feishu/begin", "feishu/login"} {
			code, out = f.send(t, path, object{"mode": "CLIENT", "code": "x", "state": "x"})
			require.Equal(t, 403, code, path)
			require.Equal(t, "FEISHU_DISABLED", out["reason"])
		}
		checkEnabled(t, f)
	}
}

// checkEnabled 开启后能取校验值，没有绑定的人得到绑定页内容，不含令牌。
func checkEnabled(t *testing.T, f *feishuRoutes) {
	t.Helper()
	f.enable(f.client)
	_, out := f.send(t, "feishu/status", nil)
	require.Equal(t, object{"enabled": true, "appId": feishutest.AppID}, out)
	_, out = f.send(t, "feishu/begin", object{"mode": "CLIENT"})
	require.Contains(t, out, "expiresIn")
	code, out := f.send(t, "feishu/login", object{"state": out["state"],
		"code": f.remote.Issue(feishutest.Person{OpenID: "ou_" + rand.Text(), TenantKey: feishutest.TenantKey, Name: "示例甲"})})
	require.Equal(t, 200, code)
	require.Equal(t, "BIND_REQUIRED", out["outcome"])
	require.Nil(t, out["tokens"])
	require.Equal(t, "示例甲", out["bindPage"].(object)["displayName"])
}

// TestFeishuPanicHTTP 处理中断时，框架和本服务的日志都没有登录码。
func TestFeishuPanicHTTP(t *testing.T) {
	f := newFeishuRoutes(t, directory.LegacyMode)
	// 数据源缺失会在查绑定时中断，此时请求里的登录码已经用过但仍属机密。
	f.enable(nil)
	out, before, framework := &bytes.Buffer{}, log.Writer(), klog.GetLogger()
	log.SetOutput(out)
	klog.SetLogger(klog.NewStdLogger(out))
	defer func() {
		log.SetOutput(before)
		klog.SetLogger(framework)
	}()
	_, begun := f.send(t, "feishu/begin", object{"mode": "CLIENT"})
	secret := f.remote.Issue(feishutest.Person{OpenID: "ou_" + rand.Text(), TenantKey: feishutest.TenantKey, Name: "示例甲"})
	// 请求正文里有登录码和校验值，框架默认会整段打印。
	code, reply := f.send(t, "feishu/login", object{"state": begun["state"], "code": secret})
	require.Equal(t, 503, code)
	require.Equal(t, "PLAT_UNAVAILABLE", reply["reason"])
	require.Contains(t, out.String(), "FEISHU_PANIC")
	require.NotContains(t, out.String(), secret)
	require.NotContains(t, out.String(), begun["state"])
}
