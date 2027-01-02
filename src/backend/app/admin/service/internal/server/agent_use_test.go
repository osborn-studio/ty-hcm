// 令牌每次使用时的核对：失效立即生效、说法相同、只读、范围和次数。
package server_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestAgentUseScopes 范围外的拒绝。本人资料不看账套，其他三项进入令牌选定的账套。
func TestAgentUseScopes(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	c := f.clerk(t, "clerk_a", "directory:org:read")
	token := f.issue(t, c.token, "profile:self", "org:read")
	me := f.use(token, "me").body["data"].(object)
	require.Equal(t, []any{float64(c.user), 0.0, 1.0}, []any{me["user"], me["book"], me["tenant"]})
	org := f.use(token, "org-units").body["data"].(object)
	require.NotZero(t, org["book"])
	require.Zero(t, org["tenant"])
	for _, name := range []string{"todos", "positions"} {
		refused(t, f.use(token, name), 403, "FORBIDDEN")
	}
	// 权限收回以后，令牌里写着也读不到，本人资料不受影响。
	f.db.Client.RolePermission.Delete().ExecX(viewer.NewSystemViewerContext(t.Context()))
	refused(t, f.use(token, "org-units"), 403, "FORBIDDEN")
	require.Equal(t, 200, f.use(token, "me").code)
}

// TestAgentUseBook 进不了账套以后，看账套的几项都读不到，令牌自己的情况还能看。
func TestAgentUseBook(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	c := f.clerk(t, "clerk_a", "directory:org:read")
	token := f.issue(t, c.token, "todo:self", "org:read", "profile:self")
	require.Equal(t, 200, f.use(token, "todos").code)
	// 授权到期，角色还在。
	f.db.Client.HcmDirectGrant.Update().SetValidUntil(time.Now()).ExecX(viewer.NewSystemViewerContext(t.Context()))
	for _, name := range []string{"todos", "org-units"} {
		refused(t, f.use(token, name), 403, "FORBIDDEN")
	}
	require.Equal(t, 200, f.use(token, "me").code)
	require.Equal(t, 200, f.use(token, "token").code)
}

// TestAgentUseSame 没带、写法不对、不认识、到期、撤销、停用、改口令和网页登录，401 的返回逐字节相同。
func TestAgentUseSame(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	want := f.use("", "me")
	refused(t, want, 401, "UNAUTHENTICATED")
	require.Equal(t, []string{"Bearer"}, want.header.Values("WWW-Authenticate"))
	bad := map[string]string{"写法不对": "oshrm_pat_short", "不认识": "oshrm_pat_" + strings.Repeat("A", 43), "网页登录": f.token}
	// 每种原因各用一个人，互不影响。
	for name, change := range agentDeaths(f) {
		c := f.clerk(t, fmt.Sprintf("clerk_%d", len(bad)), "directory:org:read")
		bad[name] = f.issue(t, c.token, "todo:self", "profile:self")
		require.Equal(t, 200, f.use(bad[name], "me").code)
		change(t, c)
	}
	for name, token := range bad {
		for _, path := range []string{"me", "todos", "token"} {
			require.Equal(t, sameText(want), sameText(f.use(token, path)), name)
		}
	}
}

// agentDeaths 让令牌失效的各种变化。
func agentDeaths(f *agentBook) map[string]func(*testing.T, clerk) {
	out := map[string]func(*testing.T, clerk){
		"到期": func(t *testing.T, c clerk) {
			_, err := schemaConn(t, f.fixture).Exec("UPDATE hcm_agent_token SET created_at=now()-interval '31 days',expires_at=now() WHERE user_id=$1", c.user)
			require.NoError(t, err)
		},
		"撤销": func(t *testing.T, c clerk) {
			got := f.web(c.token, agentRevokePath, object{"id": f.tokens(t, c.token)[0]["id"], "requestKey": "stop"})
			require.Equal(t, 200, got.code, got.raw)
		},
	}
	// 与取回前的变化用同一份写法。
	for _, name := range []string{"账号停用", "改了口令", "推进代次"} {
		out[name] = func(t *testing.T, c clerk) { agentChanges(f, c)[name](t) }
	}
	return out
}

// TestAgentUseRebind 换了对应的员工，旧令牌马上失效，清单里说明已不能用。
func TestAgentUseRebind(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	_, login := bindEditor(t, f.fixture)
	web := f.as("").call(t, "login", login, 200)["access_token"]
	token := f.issue(t, web, "profile:self")
	require.Equal(t, 200, f.use(token, "me").code)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	old := db.HcmPersonBinding.Query().Where(hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	db.HcmPersonBinding.UpdateOne(old).SetEndedAt(time.Now()).ExecX(ctx)
	db.HcmPersonBinding.Create().SetUserID(old.UserID).SetPersonKey("m2").SetEvidenceRef("换绑").SetBoundAt(time.Now()).ExecX(ctx)
	refused(t, f.use(token, "me"), 401, "UNAUTHENTICATED")
	again := f.as("").call(t, "login", login, 200)["access_token"]
	require.Equal(t, []any{"INVALID"}, f.statuses(t, again))
}

// TestAgentUseFeishu 从飞书登录的人也能允许。解绑以后网页登录退出，令牌照常可用。
func TestAgentUseFeishu(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	_, login := bindEditor(t, f.fixture)
	web := f.bound(t, openIDFor(), login)
	token := f.issue(t, web, "profile:self")
	require.Equal(t, 200, unbindCode(f.feishuBook, web, login["password"]))
	f.as(web).call(t, "me", nil, 401)
	require.Equal(t, 200, f.use(token, "me").code)
}

// TestAgentUseDisable 管理员停用账号，令牌马上失效，重新启用也不复活。
func TestAgentUseDisable(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	id, login := bindEditor(t, f.fixture)
	web := f.as("").call(t, "login", login, 200)["access_token"]
	token := f.issue(t, web, "profile:self")
	for _, action := range []string{"DISABLE", "ENABLE"} {
		in := actionInput(detail(t, f.fixture, object{"id": id}), action)
		f.call(t, changePath, confirmInput(t, f.fixture, in), 200)
		refused(t, f.use(token, "me"), 401, "UNAUTHENTICATED")
	}
	again := f.as("").call(t, "login", login, 200)["access_token"]
	require.Equal(t, []any{"INVALID"}, f.statuses(t, again))
}

// TestAgentUseMidway 读取途中令牌被撤销或账号停用，已读到的内容不返回。
func TestAgentUseMidway(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	for n, change := range []func(*testing.T, clerk){agentDeaths(f)["撤销"], agentDeaths(f)["账号停用"]} {
		c := f.clerk(t, fmt.Sprintf("clerk_%d", n), "directory:org:read")
		token := f.issue(t, c.token, "todo:self")
		f.during = func(context.Context, *ent.Client) { change(t, c) }
		refused(t, f.use(token, "todos"), 401, "UNAUTHENTICATED")
		f.during = nil
	}
}

// TestAgentUseReadOnly 取数的事务由数据库保证只读，写入会失败。
func TestAgentUseReadOnly(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token := f.issue(t, f.token, "todo:self")
	var failed error
	f.during = func(ctx context.Context, db *ent.Client) {
		failed = db.HcmAgentToken.Update().SetRevokeReason("改动").Exec(ctx)
	}
	f.use(token, "todos")
	require.ErrorContains(t, failed, "read-only")
	require.Nil(t, f.rows(t)[0].RevokeReason)
}

// TestAgentUseTouch 最后使用时间十分钟内只写一次，被拒绝的请求不算使用。
func TestAgentUseTouch(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token := f.issue(t, f.token, "todo:self")
	refused(t, f.use(token, "me"), 403, "FORBIDDEN")
	require.Nil(t, f.rows(t)[0].LastUsedAt)
	f.use(token, "todos")
	first := *f.rows(t)[0].LastUsedAt
	f.pass(9 * time.Minute)
	f.use(token, "todos")
	require.Equal(t, first, *f.rows(t)[0].LastUsedAt)
	f.pass(2 * time.Minute)
	f.use(token, "todos")
	require.True(t, f.rows(t)[0].LastUsedAt.After(first.Add(10*time.Minute)))
}

// TestAgentUseSeparate 令牌调网页接口都当成没登录，也不能拿来允许、签发或撤销。
func TestAgentUseSeparate(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token := f.issue(t, f.token, "profile:self", "todo:self", "org:read", "position:read")
	_, code := f.begin(t)
	for _, path := range []string{"me", "perm-codes", "routes", "books", "hcm/roles", "hcm/my-profile", "users"} {
		f.as(token).call(t, path, nil, 401)
	}
	for path, body := range map[string]object{agentViewPath: {"userCode": code}, agentListPath: {}, agentRevokePath: {"id": "1", "requestKey": "k"},
		agentDecidePath: {"userCode": code, "decision": "DENY", "requestKey": "k"}, agentAdminListPath: {"userId": 1},
		agentAdminRevokePath: {"userId": 1, "id": "1", "reason": "停用", "requestKey": "k"}, "logout": {}} {
		require.Equal(t, 401, f.web(token, path, body).code, path)
	}
}

// TestAgentUseRates 每个令牌每分钟六十次。无效令牌每个地址二十次，同一地址的有效令牌不受影响。
func TestAgentUseRates(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token, other := f.issue(t, f.token, "profile:self"), f.issue(t, f.token, "profile:self")
	for range 60 {
		require.Equal(t, 200, f.use(token, "token").code)
	}
	refused(t, f.use(token, "token"), 429, "RATE_LIMITED")
	// 同一地址的无效令牌另外计数。
	wrong := agentCall{path: "/agent/v1/me", token: "oshrm_pat_x", addr: "203.0.113.7"}
	for range 20 {
		refused(t, f.send(wrong), 401, "UNAUTHENTICATED")
	}
	got := f.send(wrong)
	refused(t, got, 429, "RATE_LIMITED")
	require.NotEmpty(t, got.header.Get("Retry-After"))
	require.Equal(t, 200, f.send(agentCall{path: "/agent/v1/me", token: other, addr: "203.0.113.7"}).code)
	f.pass(time.Minute)
	require.Equal(t, 200, f.use(token, "token").code)
}

// agentPaths 约定里的全部地址和不存在的地址。
var agentPaths = []string{"login/start", "login/poll", "token", "me", "todos", "org-units", "positions", "", "nothing", "me/", "../v1/me"}

// TestAgentClosed 开关关闭或没有装配时，全部地址都是 503，包括不存在的。清单和撤销照常可用。
func TestAgentClosed(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token := f.issue(t, f.token, "profile:self")
	f.openAgent(agenttoken.Setup{Installed: true})
	checkAgentClosed(t, f, token)
	list := f.web(f.token, agentListPath, object{})
	require.Equal(t, []any{200, false, 1}, []any{list.code, list.body["enabled"], len(f.tokens(t, f.token))})
	out := f.web(f.token, agentRevokePath, object{"id": f.tokens(t, f.token)[0]["id"], "requestKey": "stop"})
	require.Equal(t, []any{200, false}, []any{out.code, out.body["enabled"]})
	require.Equal(t, []any{"REVOKED"}, f.statuses(t, f.token))
	f.platform.Agent = nil
	checkAgentClosed(t, f, token)
}

// checkAgentClosed 每个地址、每种方法都一样。
func checkAgentClosed(t *testing.T, f *agentBook, token string) {
	t.Helper()
	for _, path := range agentPaths {
		for _, q := range []agentCall{{token: token}, {body: object{"deviceName": "甲", "channel": "cli"}}, {method: "DELETE"}} {
			q.path = "/agent/v1/" + path
			refused(t, f.send(q), 503, "UNAVAILABLE")
		}
	}
	for _, path := range []string{agentViewPath, agentDecidePath} {
		denied(t, f.web(f.token, path, object{"userCode": "BBBB-BBBB"}), 503, "AGENT_DISABLED")
	}
}

// TestAgentMissing 库里还没有这张表时只关掉这一项，其他功能照常，清单为空。
func TestAgentMissing(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	_, err := schemaConn(t, f.fixture).Exec("DROP TABLE hcm_agent_token")
	require.NoError(t, err)
	ok, err := agenttoken.Installed(t.Context(), f.db.MaintenanceSQL())
	require.True(t, !ok && err == nil)
	f.openAgent(agenttoken.Setup{Open: true})
	checkAgentClosed(t, f, "oshrm_pat_x")
	// 没有表时清单是空的，撤销按不存在处理，别的接口照常。
	got := f.web(f.token, agentListPath, object{})
	require.Equal(t, []any{200, false}, []any{got.code, got.body["enabled"]})
	require.Empty(t, f.tokens(t, f.token))
	denied(t, f.web(f.token, agentRevokePath, object{"id": "1", "requestKey": "k"}), 404, "AGENT_TOKEN_NOT_FOUND")
	require.Equal(t, 200, f.web(f.token, agentAdminListPath, object{"userId": 1}).code)
	f.call(t, "me", nil, 200)
}

// TestAgentPaths 未知地址 404，没有接上只读接口时也是 404，返回都不许缓存。
func TestAgentPaths(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token := f.issue(t, f.token, "profile:self")
	for _, path := range []string{"", "nothing", "me/", "../v1/me", "login", "login/start/x"} {
		refused(t, f.use(token, path), 404, "NOT_FOUND")
	}
	refused(t, f.send(agentCall{path: "/agent/v1/me", token: token, method: "POST"}), 404, "NOT_FOUND")
	refused(t, f.send(agentCall{path: "/agent/v1/token?token=" + token}), 400, "VALIDATION")
	// 编号在返回头和正文里相同，内容不让缓存。
	got := f.use(token, "me")
	require.Equal(t, []string{"no-store", "application/json"}, []string{got.header.Get("Cache-Control"), got.header.Get("Content-Type")})
	require.Regexp(t, requestID, got.header.Get("X-Request-Id"))
	require.Equal(t, got.header.Get("X-Request-Id"), got.body["meta"].(object)["requestId"])
	f.platform.AgentReads = nil
	refused(t, f.use(token, "me"), 404, "NOT_FOUND")
	require.Equal(t, 200, f.use(token, "token").code)
}
