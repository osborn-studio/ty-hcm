// 短码登录从发起到取回的全部情况，走真实路由和 PostgreSQL。
package server_test

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/pkg/entgo/viewer"
)

// keysOf 返回里的字段名，已排序。
func keysOf(in any) []string {
	out := []string{}
	for k := range in.(object) {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// TestAgentLoginFlow 发起、核对、允许、取回、看状态、撤销，逐步核对字段，令牌只给一次。
func TestAgentLoginFlow(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	device, code := f.begin(t)
	view := f.web(f.token, agentViewPath, object{"userCode": " " + strings.ToLower(code) + " "})
	require.Equal(t, 200, view.code, view.raw)
	require.Equal(t, []string{"books", "channel", "deviceName", "expiresAt", "profile", "startedAt"}, keysOf(view.body))
	require.Equal(t, []any{"模拟电脑", "cli", true}, []any{view.body["deviceName"], view.body["channel"], view.body["profile"]})
	book := view.body["books"].([]any)[0].(object)
	require.Equal(t, []any{"todo:self", "org:read", "position:read"}, book["scopes"])
	// 网页还没点，命令行继续等。
	waiting := f.poll(device)
	require.Equal(t, []any{200, true, "pending_login"}, []any{waiting.code, waiting.body["ok"], waiting.body["status"]})
	require.Equal(t, 200, f.web(f.token, agentDecidePath, f.allowance(f.token, code, "org:read", "profile:self")).code)
	require.Empty(t, f.rows(t), "允许时不能生成令牌")
	got := f.poll(device)
	data := got.body["data"].(object)
	require.Equal(t, []string{"book", "deviceName", "expiresAt", "scopes", "token"}, keysOf(data))
	require.Equal(t, []any{"profile:self", "org:read"}, data["scopes"])
	require.Equal(t, book["name"], data["book"])
	require.Regexp(t, `^oshrm_pat_[A-Za-z0-9_-]{43}$`, data["token"])
	refused(t, f.poll(device), 401, "UNAUTHENTICATED")
	checkAgentStatus(t, f, data)
}

// checkAgentStatus 令牌看到的四项与取回时相同，撤销以后马上失效。
func checkAgentStatus(t *testing.T, f *agentBook, data object) {
	t.Helper()
	token := data["token"].(string)
	delete(data, "token")
	require.Equal(t, data, f.use(token, "token").body["data"])
	row := f.tokens(t, f.token)[0]
	require.Equal(t, []string{"book", "channel", "createdAt", "deviceName", "expiresAt", "id", "lastUsedAt", "scopes", "status"}, keysOf(row))
	require.Equal(t, "ACTIVE", row["status"])
	out := f.web(f.token, agentRevokePath, object{"id": row["id"], "requestKey": "stop"})
	require.Equal(t, 200, out.code, out.raw)
	require.Equal(t, "REVOKED", out.body["items"].([]any)[0].(object)["status"])
	refused(t, f.use(token, "token"), 401, "UNAUTHENTICATED")
}

// TestAgentLoginStart 电脑名字去掉控制字符，内容不合规、带网址参数和方法不对都拒绝。
func TestAgentLoginStart(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	const path = "/agent/v1/login/start"
	got := f.send(agentCall{path: path, body: object{"deviceName": " 模拟\x00\u202e电脑\n ", "channel": "mcp"}})
	data := got.body["data"].(object)
	require.Equal(t, []string{"deviceCode", "expiresIn", "interval", "userCode", "verificationPath"}, keysOf(data))
	require.Equal(t, []any{"/agent-login?code=" + data["userCode"].(string), 600.0, 5.0}, []any{data["verificationPath"], data["expiresIn"], data["interval"]})
	view := f.web(f.token, agentViewPath, object{"userCode": data["userCode"]})
	require.Equal(t, []any{"模拟电脑", "mcp"}, []any{view.body["deviceName"], view.body["channel"]})
	require.Equal(t, 200, f.send(agentCall{path: path, body: object{"deviceName": strings.Repeat("字", 64), "channel": "cli"}}).code)
	for _, body := range []any{object{"deviceName": "", "channel": "cli"}, object{"deviceName": "\n\u200b", "channel": "cli"},
		object{"deviceName": strings.Repeat("字", 65), "channel": "cli"}, object{"deviceName": "甲", "channel": "web"}, object{"deviceName": "甲"},
		// 多出来的字段、不是 JSON、两份内容和过长的正文。
		object{"deviceName": "甲", "channel": "cli", "userId": 1}, "", "[]", `{"deviceName":"甲","channel":"cli"}{}`,
		object{"deviceName": "甲", "channel": strings.Repeat("c", 5000)}} {
		refused(t, f.send(agentCall{path: path, body: body}), 400, "VALIDATION")
	}
	refused(t, f.send(agentCall{path: path + "?token=x", body: object{"deviceName": "甲", "channel": "cli"}}), 400, "VALIDATION")
	refused(t, f.send(agentCall{path: path}), 404, "NOT_FOUND")
}

// TestAgentLoginStartRate 同一地址每分钟十次，别的地址不受影响。
func TestAgentLoginStartRate(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	q := agentCall{path: "/agent/v1/login/start", addr: "203.0.113.9", body: object{"deviceName": "甲", "channel": "cli"}}
	for range 10 {
		require.Equal(t, 200, f.send(q).code)
	}
	got := f.send(q)
	refused(t, got, 429, "RATE_LIMITED")
	require.Regexp(t, `^[1-9][0-9]?$`, got.header.Get("Retry-After"))
	f.begin(t)
	f.pass(time.Minute)
	require.Equal(t, 200, f.send(q).code)
}

// TestAgentLoginPoll 查得太快、拒绝、过期和不认识分别怎么回答。
func TestAgentLoginPoll(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	device, code := f.begin(t)
	require.Equal(t, 200, f.poll(device).code)
	fast := f.send(agentCall{path: "/agent/v1/login/poll", body: object{"deviceCode": device}})
	refused(t, fast, 429, "RATE_LIMITED")
	require.Equal(t, "4", fast.header.Get("Retry-After"))
	out := f.web(f.token, agentDecidePath, object{"userCode": code, "decision": "DENY", "requestKey": "no"})
	require.Equal(t, []any{200, "DENY"}, []any{out.code, out.body["decision"]})
	refused(t, f.poll(device), 403, "FORBIDDEN")
	// 过期和不认识说法相同。
	late, lateCode := f.begin(t)
	f.pass(10 * time.Minute)
	expired, unknown := f.poll(late), f.poll("oshrm_dev_"+strings.Repeat("A", 43))
	require.Equal(t, sameText(expired), sameText(unknown))
	refused(t, expired, 401, "UNAUTHENTICATED")
	denied(t, f.web(f.token, agentViewPath, object{"userCode": lateCode}), 404, "AGENT_CODE_INVALID")
	require.Empty(t, f.rows(t))
}

// requestID 每次请求都不同的编号，比较返回前先去掉。
var requestID = regexp.MustCompile(`req-[A-Z0-9]+`)

// sameText 去掉请求编号以后的状态、返回头和正文。
func sameText(r agentReply) []any {
	h := r.header.Clone()
	h.Del("X-Request-Id")
	return []any{r.code, h, requestID.ReplaceAllString(r.raw, "")}
}

// TestAgentCollectOnce 两个请求同时来取，只有一个拿到，库里也只有一条。
func TestAgentCollectOnce(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	device := f.allowed(t, f.token, "todo:self")
	codes := together(func() int { return f.poll(device).code }, func() int { return f.poll(device).code })
	require.Equal(t, []int{200, 401}, codes)
	require.Len(t, f.rows(t), 1)
}

// together 同时执行，返回排好序的结果。
func together(runs ...func() int) []int {
	out := make([]int, len(runs))
	var wg sync.WaitGroup
	for n, run := range runs {
		wg.Go(func() { out[n] = run() })
	}
	wg.Wait()
	slices.Sort(out)
	return out
}

// jammed 先不让令牌表写入，等几个请求都停在锁上再放开，确保它们真的同时在办。
func jammed(t *testing.T, f *agentBook, runs ...func() int) []int {
	t.Helper()
	db := schemaConn(t, f.fixture)
	tx, err := db.Begin()
	require.NoError(t, err)
	_, err = tx.Exec("LOCK TABLE hcm_agent_token IN SHARE MODE")
	require.NoError(t, err)
	out := make(chan []int, 1)
	go func() { out <- together(runs...) }()
	// 没有账号锁时，几个请求都会数完个数再停下，放开后就会超过。
	waiting := func() bool {
		var n int
		err := db.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'").Scan(&n)
		return err == nil && n == len(runs)
	}
	stuck := assert.Eventually(t, waiting, 5*time.Second, 20*time.Millisecond, "请求没有同时停在锁上")
	require.NoError(t, tx.Rollback())
	got := <-out
	require.True(t, stuck)
	return got
}

// TestAgentLimit 最多五个。允许时先说明，同时取两个也不能超过。
func TestAgentLimit(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	for range 4 {
		f.issue(t, f.token, "profile:self")
	}
	one, two, third := f.allowed(t, f.token, "profile:self"), f.allowed(t, f.token, "todo:self"), f.allowed(t, f.token, "profile:self")
	require.Equal(t, []int{200, 403}, jammed(t, f, func() int { return f.poll(one).code }, func() int { return f.poll(two).code }))
	require.Len(t, f.rows(t), 5)
	require.Contains(t, refused(t, f.poll(third), 403, "FORBIDDEN")["message"], "5 个")
	_, code := f.begin(t)
	in := f.allowance(f.token, code, "profile:self")
	denied(t, f.web(f.token, agentDecidePath, in), 409, "AGENT_TOKEN_LIMIT")
	// 撤销一个以后，同一个短码和编号可以接着办。
	f.web(f.token, agentRevokePath, object{"id": f.tokens(t, f.token)[0]["id"], "requestKey": "free"})
	require.Equal(t, 200, f.web(f.token, agentDecidePath, in).code)
}

// TestAgentLimitStale 到期的和因账号变化失效的不占名额。
func TestAgentLimitStale(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	for range 5 {
		f.issue(t, f.token, "profile:self")
	}
	f.pass(31 * 24 * time.Hour)
	f.issue(t, f.token, "profile:self")
	require.Equal(t, []any{"ACTIVE", "EXPIRED", "EXPIRED", "EXPIRED", "EXPIRED", "EXPIRED"}, f.statuses(t, f.token))
}

// agentChanges 允许以后、取回以前可能发生的变化，以及取回时给出的原因。
func agentChanges(f *agentBook, c clerk) map[string]func(*testing.T) string {
	db := f.db.Client
	return map[string]func(*testing.T) string{
		// 这三种是账号变了。
		"账号停用": func(t *testing.T) string {
			db.User.UpdateOneID(c.user).SetStatus("DISABLED").ExecX(viewer.NewSystemViewerContext(t.Context()))
			return "账号"
		},
		"改了口令": func(t *testing.T) string {
			db.UserCredential.Update().Where(usercredential.UserID(c.user)).SetCredential("changed").ExecX(viewer.NewSystemViewerContext(t.Context()))
			return "账号"
		},
		"推进代次": func(t *testing.T) string {
			db.HcmAccountEpoch.Update().Where(hcmaccountepoch.ID(int64(c.user))).AddVersion(1).ExecX(viewer.NewSystemViewerContext(t.Context()))
			return "账号"
		},
		// 下面两种账号没变，只是读不到了。
		"收回权限": func(t *testing.T) string {
			db.RolePermission.Delete().ExecX(viewer.NewSystemViewerContext(t.Context()))
			return "权限"
		},
		"收回角色": func(t *testing.T) string { return dropRole(t, f, c) },
	}
}

// dropRole 停用这个人的角色，角色本身还在。
func dropRole(t *testing.T, f *agentBook, c clerk) string {
	t.Helper()
	f.db.Client.MembershipRole.Update().Where(membershiprole.RoleID(c.role)).SetStatus(membershiprole.StatusDisabled).ExecX(viewer.NewSystemViewerContext(t.Context()))
	return "权限"
}

// TestAgentCollectChanged 允许以后账号或权限变了，取不到令牌，再来取还是同一个原因。
func TestAgentCollectChanged(t *testing.T) {
	for _, name := range []string{"账号停用", "改了口令", "推进代次", "收回权限", "收回角色"} {
		t.Run(name, func(t *testing.T) {
			f := withAgent(t, templateFixture(t))
			c := f.clerk(t, "clerk_a", "directory:org:read")
			device := f.allowed(t, c.token, "org:read")
			want := agentChanges(f, c)[name](t)
			// 再来取还是同一个原因，库里什么都没有写。
			for range 2 {
				require.Contains(t, refused(t, f.poll(device), 403, "FORBIDDEN")["message"], want)
			}
			require.Empty(t, f.rows(t))
			require.Empty(t, f.events(t, agenttoken.ActionIssue))
		})
	}
}

// TestAgentRestart 重启以后令牌照常有效，进行中的登录要重新发起。
func TestAgentRestart(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token, device := f.issue(t, f.token, "todo:self"), f.allowed(t, f.token, "todo:self")
	f.openAgent(agenttoken.Setup{Installed: true, Open: true})
	require.Equal(t, 200, f.use(token, "todos").code)
	refused(t, f.poll(device), 401, "UNAUTHENTICATED")
}
