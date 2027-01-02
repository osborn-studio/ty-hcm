// AI 接入用例共用的真实 PostgreSQL 企业、可拨动的时间和四个只读接口的替身。
package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/pkg/entgo/viewer"
)

// 网页六个接口的路径。
const (
	agentViewPath        = "agent-logins/view"
	agentDecidePath      = "agent-logins/decide"
	agentListPath        = "agent-tokens/list"
	agentRevokePath      = "agent-tokens/revoke"
	agentAdminListPath   = "enterprise-users/agent-tokens/list"
	agentAdminRevokePath = "enterprise-users/agent-tokens/revoke"
)

// agentNeeds 四个只读接口各自要的范围。
var agentNeeds = map[string]agentaccess.Scope{"me": agentaccess.ProfileSelf, "todos": agentaccess.TodoSelf,
	"org-units": agentaccess.OrgRead, "positions": agentaccess.PositionRead}

// agentBook 已开启 AI 接入的真实企业，令牌为管理员。
type agentBook struct {
	*feishuBook
	shift  atomic.Int64                       // 时间拨快了多少
	serial atomic.Int32                       // 每次请求换一个来源地址，次数限制的用例自己指定
	during func(context.Context, *ent.Client) // 读取途中要做的事
	listed bool                               // 核准名单写过没有
}

// withAgent 在已有企业上装好令牌表并打开总开关。
func withAgent(t *testing.T, f *fixture) *agentBook {
	t.Helper()
	b := &agentBook{feishuBook: withFeishu(t, f)}
	ddl, err := os.ReadFile("../data/migrations/per_agent_token.sql")
	require.NoError(t, err)
	_, err = schemaConn(t, f).ExecContext(t.Context(), string(ddl))
	require.NoError(t, err)
	b.openAgent(agenttoken.Setup{Installed: true, Open: true})
	return b
}

// openAgent 按指定开关重新装配，相当于重启：进行中的登录和次数都清零，库里的令牌保留。
func (f *agentBook) openAgent(in agenttoken.Setup) {
	in.Now = func() time.Time { return time.Now().Add(time.Duration(f.shift.Load())) }
	f.platform.OpenAgentAccess(in)
	f.platform.AgentReads = f.reads(f.platform.Agent)
}

// pass 把时间往后拨。
func (f *agentBook) pass(d time.Duration) { f.shift.Add(int64(d)) }

// reads 四个只读接口的替身，只返回核出的身份，用来证明检查和取数的接法。
func (f *agentBook) reads(session agentaccess.Session) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, out := agentaccess.RequestID(r.Context()), object{}
		err := session.Read(r, agentNeeds[strings.TrimPrefix(r.URL.Path, "/agent/v1/")], func(ctx context.Context, db *ent.Client, g agentaccess.Grant) error {
			// 读取途中要发生的事由用例指定。
			if f.during != nil {
				f.during(ctx, db)
			}
			out = object{"user": g.Actor.UserID, "book": g.Actor.BookID, "tenant": g.Profile.Tenant}
			return nil
		})
		if err != nil {
			agentaccess.Fail(w, err, id)
			return
		}
		agentaccess.Succeed(w, "ok", out, agentaccess.Meta{RequestID: id})
	})
}

// schemaConn 另开一个只指向本次随机模式的连接，绝不碰共享模式。
func schemaConn(t *testing.T, f *fixture) *sql.DB {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	schema, err := f.db.Client.HcmBook.Query().Aggregate(func(*entsql.Selector) string { return "current_schema()" }).String(ctx)
	require.NoError(t, err)
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	require.NoError(t, err)
	if u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || !strings.HasPrefix(schema, "plat_") {
		t.Fatal("不是隔离测试模式")
	}
	// 只看本用例自己的随机模式。
	args := u.Query()
	args.Set("search_path", schema)
	u.RawQuery = args.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

// agentCall 一次请求。没有正文时用 GET。
type agentCall struct {
	path   string // 完整地址
	token  string // 令牌，空值不带请求头
	addr   string // 来源地址，空值每次换一个
	method string // 空值按有没有正文决定
	body   any    // 正文，文字原样发送
}

// agentReply 一次返回。
type agentReply struct {
	code   int         // 网络状态
	header http.Header // 返回头
	raw    string      // 正文原文
	body   object      // 正文
}

// request 换成一次请求，文字正文原样发送，其余转成 JSON。
func (q agentCall) request() *http.Request {
	method, raw := http.MethodGet, []byte(nil)
	if q.body != nil {
		method = http.MethodPost
		raw, _ = json.Marshal(q.body)
	}
	if text, ok := q.body.(string); ok {
		raw = []byte(text)
	}
	// 要故意用错方法时才会指定。
	if q.method != "" {
		method = q.method
	}
	r := httptest.NewRequest(method, q.path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	return r
}

// send 走真实路由发一次请求。
func (f *agentBook) send(q agentCall) agentReply {
	r := q.request()
	n := f.serial.Add(1)
	r.RemoteAddr = fmt.Sprintf("198.18.%d.%d:9", n/250, n%250+1)
	if q.addr != "" {
		r.RemoteAddr = q.addr + ":9"
	}
	if q.token != "" {
		r.Header.Set("Authorization", "Bearer "+q.token)
	}
	// 走与真实服务相同的全部过滤器和路由。
	w := httptest.NewRecorder()
	f.http.ServeHTTP(w, r)
	out := agentReply{code: w.Code, header: w.Header(), raw: w.Body.String()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

// web 用网页登录调网页接口。
func (f *agentBook) web(token any, path string, body object) agentReply {
	held, _ := token.(string)
	return f.send(agentCall{path: "/admin/v1/" + path, token: held, body: body})
}

// use 用令牌调一个只读接口。
func (f *agentBook) use(token, name string) agentReply {
	return f.send(agentCall{path: "/agent/v1/" + name, token: token})
}

// begin 发起一次登录，返回取令牌用的凭据和短码。
func (f *agentBook) begin(t *testing.T) (string, string) {
	t.Helper()
	got := f.send(agentCall{path: "/agent/v1/login/start", body: object{"deviceName": "模拟电脑", "channel": "cli"}})
	require.Equal(t, 200, got.code, got.raw)
	data := got.body["data"].(object)
	return data["deviceCode"].(string), data["userCode"].(string)
}

// poll 查一次结果。每次之间先等够间隔。
func (f *agentBook) poll(device string) agentReply {
	f.pass(5 * time.Second)
	return f.send(agentCall{path: "/agent/v1/login/poll", body: object{"deviceCode": device}})
}

// allowance 一次允许的内容。选了看账套的范围时，自动带上第一个账套。
func (f *agentBook) allowance(web any, code string, scopes ...string) object {
	in := object{"userCode": code, "decision": "ALLOW", "scopes": scopes, "days": 30, "requestKey": "allow-" + code}
	view := f.web(web, agentViewPath, object{"userCode": code})
	if books, _ := view.body["books"].([]any); len(books) > 0 {
		in["bookId"] = books[0].(object)["bookId"]
	}
	return in
}

// allowed 发起并由本人允许，还没有取回。
func (f *agentBook) allowed(t *testing.T, web any, scopes ...string) string {
	t.Helper()
	device, code := f.begin(t)
	got := f.web(web, agentDecidePath, f.allowance(web, code, scopes...))
	require.Equal(t, 200, got.code, got.raw)
	require.Equal(t, "ALLOW", got.body["decision"])
	return device
}

// issue 从发起到取回走完一遍，返回令牌。
func (f *agentBook) issue(t *testing.T, web any, scopes ...string) string {
	t.Helper()
	got := f.poll(f.allowed(t, web, scopes...))
	require.Equal(t, 200, got.code, got.raw)
	return got.body["data"].(object)["token"].(string)
}

// tokens 本人清单里的每一项。
func (f *agentBook) tokens(t *testing.T, web any) []object {
	t.Helper()
	got := f.web(web, agentListPath, object{})
	require.Equal(t, 200, got.code, got.raw)
	rows, _ := got.body["items"].([]any)
	out := make([]object, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.(object))
	}
	return out
}

// statuses 本人清单里的状态，按返回次序。
func (f *agentBook) statuses(t *testing.T, web any) []any {
	t.Helper()
	out := []any{}
	for _, row := range f.tokens(t, web) {
		out = append(out, row["status"])
	}
	return out
}

// clerk 有指定目录权限的普通人，能进唯一的账套。
type clerk struct {
	token any    // 网页登录凭据
	user  uint32 // 账号编号
	role  uint32 // 角色编号
}

// clerk 走真实的开户和授权接口建立普通人：对上员工、给一项业务范围，再加一个只含指定目录权限的角色。
func (f *agentBook) clerk(t *testing.T, name string, codes ...string) clerk {
	t.Helper()
	f.people(t)
	in := editorInput(t, f.fixture)
	in["personKey"] = name
	data := in["directory"].(object)["data"].(object)
	data["username"] = name
	id := hireLinked(t, f.fixture, in)
	directCommit(t, f.fixture, directRequest(t, f.fixture, id, "GRANT"))
	// 业务授权让人进得了账套，目录角色决定能读什么。
	c := clerk{user: uint32(id.(float64)), role: f.post(t, name, codes)}
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	member := db.Membership.Query().Where(membership.UserID(c.user), membership.IsPrimary(true)).OnlyIDX(ctx)
	db.MembershipRole.Create().SetTenantID(1).SetMembershipID(member).SetRoleID(c.role).SetStatus(membershiprole.StatusActive).SetIsPrimary(false).ExecX(ctx)
	login := object{"username": name, "password": data["password"], "grant_type": "password"}
	c.token = f.as("").call(t, "login", login, 200)["access_token"]
	return c
}

// post 建立只含指定权限的自定义角色。
func (f *agentBook) post(t *testing.T, name string, codes []string) uint32 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	row := db.Role.Create().SetTenantID(1).SetName(name).SetCode(name).SetType(role.TypeTenant).SetStatus(role.StatusOn).SaveX(ctx)
	db.HcmRoleProfile.Create().SetID(int64(row.ID)).SetTenantID(1).SetNameKey(name).SetKind("CUSTOM").SetState("ENABLED").ExecX(ctx)
	for _, code := range codes {
		db.RolePermission.Create().SetTenantID(1).SetRoleID(row.ID).SetPermissionID(permissionID24(t, db, code)).
			SetEffect(rolepermission.EffectAllow).SetStatus(rolepermission.StatusOn).ExecX(ctx)
	}
	return row.ID
}

// people 核准名单里放够各用例要用的人，只写一次。
func (f *agentBook) people(t *testing.T) {
	t.Helper()
	if f.listed {
		return
	}
	f.listed = true
	book, rows := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())), []object{}
	// 核准名单一次写全，后面逐个开通。
	for _, tail := range "0123456789a" {
		rows = append(rows, object{"tenantId": book.TenantID, "bookId": fmt.Sprint(book.ID), "personKey": "clerk_" + string(tail), "name": "合成员工", "evidenceRef": "agent"})
	}
	raw, err := json.Marshal(rows)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "people.json")
	require.NoError(t, os.WriteFile(file, raw, 0o600))
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", file)
}

// rows 库里全部令牌。
func (f *agentBook) rows(t *testing.T) []*ent.HcmAgentToken {
	t.Helper()
	return f.db.Client.HcmAgentToken.Query().Order(ent.Asc("id")).AllX(viewer.NewSystemViewerContext(t.Context()))
}

// refused 核对 /agent/v1/ 的失败返回。
func refused(t *testing.T, got agentReply, code int, name string) object {
	t.Helper()
	require.Equal(t, code, got.code, got.raw)
	require.Equal(t, []any{false, "error"}, []any{got.body["ok"], got.body["status"]})
	fault := got.body["error"].(object)
	require.Equal(t, name, fault["code"])
	require.Equal(t, got.header.Get("X-Request-Id"), fault["requestId"])
	return fault
}

// denied 核对网页接口的失败原因。
func denied(t *testing.T, got agentReply, code int, reason string) {
	t.Helper()
	require.Equal(t, []any{code, reason}, []any{got.code, got.body["reason"]}, got.raw)
}

// panicking 处理途中中断的只读接口。
type panicking struct{}

// ServeHTTP 中断的内容里带一段不能进日志的文字。
func (panicking) ServeHTTP(http.ResponseWriter, *http.Request) { panic("synthetic-secret") }
