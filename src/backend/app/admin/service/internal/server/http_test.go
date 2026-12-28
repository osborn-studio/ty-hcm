// 使用随机测试模式从 Kratos 实际路由验证完整的管理链路。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
)

type object = map[string]any

// 同一连接池上替换服务实例，核对持久化数据。
type fixture struct {
	auth     *identity.Manager // 与选账 HTTP 共用登录态，供事务内核验测试复核。
	platform *service.Platform // 供接线用例替换独立的材料夹具。
	views    *views0015        // 仅测试注入，独立实例的核看替身。
	db       *localdb.Database
	http     http.Handler
	login    object
	key      string
	token    string
}

// 每次测试只在本机专用空白模式中生成数据。
func start(t *testing.T) *fixture {
	t.Helper()
	db := startDB(t)
	key, secret := rand.Text()[:16], rand.Text()
	a, err := db.Account(t.Context(), "operator", secret)
	ensure(t, err)
	ensure(t, roles.New(db.Client).EnsurePresets(t.Context(), a.TenantID))
	ensure(t, db.BindAdmin(t.Context(), a))
	scopetest.Grant(t, db.Client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	data, err := crypto.AesEncrypt([]byte(secret), []byte(key), []byte(key))
	ensure(t, err)
	login := object{"username": "operator", "password": base64.StdEncoding.EncodeToString(data), "grant_type": "password"}
	f := &fixture{db: db, login: login, key: key}
	f.restart()
	return f
}

// startDB 创建独立模式并在退出时关闭。
func startDB(t *testing.T) *localdb.Database {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未配置隔离库")
	}
	db, err := localdb.OpenTest(t.Context(), raw)
	ensure(t, err)
	t.Cleanup(db.Close)
	ensure(t, db.Prepare(t.Context()))
	return db
}

// 初始化或重建会话与预览缓存。
func (f *fixture) restart() {
	auth := identity.New(f.db.Client, f.key)
	r := roles.New(f.db.Client)
	svc := service.NewPlatform(auth, r, accounts.New(r, auth), service.Management{Allocations: allocation.New(f.db.Client, r), Authority: adminchange.New(r)})
	svc.Database = f.db.Client
	f.http = server.NewHTTP(svc)
}

// 初始化失败时只打印业务错误，不回显登录参数。
func ensure(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// companyNow 按公司时区取当前时刻，夹具的业务日和授权起止日都由它推算；UTC 日期在上海零点到八点比公司当天早一天。
func companyNow(t *testing.T) time.Time {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	return time.Now().In(zone)
}

// 按前端格式发送真实 HTTP 消息，验证状态码。
func (f *fixture) call(t *testing.T, path string, input object, want int) object {
	t.Helper()
	method := http.MethodGet
	if input != nil {
		method = http.MethodPost
	}
	body, err := json.Marshal(input)
	ensure(t, err)
	req := httptest.NewRequest(method, "/admin/v1/"+path, bytes.NewReader(body))
	// 已登录请求与访客请求复用同一路径，只按夹具提供的当前身份发送。
	req.Header.Set("Content-Type", "application/json")
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var got object
	ensure(t, json.Unmarshal(out.Body.Bytes(), &got))
	if out.Code != want {
		t.Fatalf("%s 期望 %d 实际 %d 错误码 %v %v", path, want, out.Code, got["reason"], got["message"])
	}
	return got
}

// 校验认证会话、导航、权限码和退出。
func TestLoginHTTP(t *testing.T) {
	f := start(t)
	f.call(t, "me", nil, 401)
	f.call(t, "login", object{"username": "operator", "password": "bad", "grant_type": "password"}, 401)
	tokens := f.call(t, "login", f.login, 200)
	f.token = tokens["access_token"].(string)
	if f.call(t, "me", nil, 200)["homePath"] != "/hcm/roles" {
		t.Fatal("登录后未进入管理页面")
	}
	// 菜单必须来自刚完成认证的会话。
	if len(f.call(t, "routes", nil, 200)["items"].([]any)) != 1 {
		t.Fatal("菜单缺失")
	}
	assertAdminCodes(t, f)
	refresh := object{"refresh_token": tokens["refresh_token"], "grant_type": "refresh_token"}
	renewed := f.call(t, "refresh-token", refresh, 200)
	f.call(t, "refresh-token", refresh, 401)
	f.token = renewed["access_token"].(string)
	f.call(t, "logout", object{}, 200)
	f.call(t, "me", nil, 401)
}

// 预览不写库，提交后即使响应丢失也只生成一个角色。
func TestRoleHTTP(t *testing.T) {
	f := start(t)
	f.call(t, "hcm/roles", nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	body := object{"name": "试点门店店长", "description": "管理本店排班", "requestKey": rand.Text(), "action": "CREATE"}
	p := f.call(t, "hcm/roles/preview", body, 200)
	page := "hcm/roles?page=1&pageSize=2"
	before := f.call(t, page, nil, 200)
	// 先核对预览后的总数及分页，再验证确认请求的幂等性。
	if before["total"] != "4" || len(before["items"].([]any)) != 2 {
		t.Fatal("预览落库或分页错误")
	}
	body["guardVersion"] = p["guardVersion"]
	row := f.call(t, "hcm/roles/change", body, 200)
	if row["state"] != "DRAFT" || row["kind"] != "CUSTOM" {
		t.Fatal("初始角色状态错误")
	}
	f.replayRole(t, body, row["id"])
}

// replayRole 宿主重启后仍然只认已经受理的操作。
func (f *fixture) replayRole(t *testing.T, body object, id any) {
	t.Helper()
	page := "hcm/roles?page=1&pageSize=2"
	f.restart()
	f.call(t, "me", nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	again := f.call(t, "hcm/roles/change", body, 200)
	if again["id"] != id || f.call(t, page, nil, 200)["total"] != "5" {
		t.Fatal("重启后重复受理")
	}
}

// assertAdminCodes 核对全部管理能力，不授予业务权限。
func assertAdminCodes(t *testing.T, f *fixture) {
	want := []any{"hcm:role:read", "hcm:role:manage", "hcm:account:read", "hcm:account:manage"}
	if !slices.Equal(f.call(t, "perm-codes", nil, 200)["codes"].([]any), want) {
		t.Fatal("管理权限错误")
	}
}
