// 留痕：令牌、取令牌的凭据和完整短码不进库、日志、业务记录和其他返回。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"testing"

	"entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
)

// byID 组织按编号从小到大。
var byID = orgunit.ByID(sql.OrderAsc())

// captureLog 收下这段时间的运行日志。
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf, old := &bytes.Buffer{}, log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return buf
}

// TestAgentTraces 走完整流程以后，逐张表、日志和全部返回里都搜不到三种秘密。
func TestAgentTraces(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	logs := captureLog(t)
	device, code := f.begin(t)
	view := f.web(f.token, agentViewPath, object{"userCode": code})
	decided := f.web(f.token, agentDecidePath, f.allowance(f.token, code, "todo:self"))
	got := f.poll(device)
	token := got.body["data"].(object)["token"].(string)
	replies := []string{view.raw, decided.raw, f.use(token, "todos").raw, f.use(token, "token").raw, f.use(token, "me").raw, f.poll(device).raw}
	// 网页接口和写错的地址也一起看。
	id := f.tokens(t, f.token)[0]["id"]
	replies = append(replies, f.web(f.token, agentListPath, object{}).raw, f.web(f.token, agentRevokePath, object{"id": id, "requestKey": "stop"}).raw,
		f.send(agentCall{path: "/agent/v1/" + token}).raw, f.send(agentCall{path: "/agent/v1/me?token=" + token, token: token}).raw)
	for _, secret := range []string{token, device, code, strings.TrimPrefix(token, "oshrm_pat_"), strings.TrimPrefix(device, "oshrm_dev_")} {
		require.NotContains(t, logs.String(), secret)
		require.NotContains(t, strings.Join(replies, "\n"), secret)
		require.Empty(t, tablesWith(t, f, secret))
	}
	// 摘要只在令牌表里，日志、返回和业务记录都没有。
	digest := f.rows(t)[0].TokenDigest
	require.Equal(t, []string{"hcm_agent_token"}, tablesWith(t, f, digest))
	require.NotContains(t, logs.String()+strings.Join(replies, ""), digest)
}

// tablesWith 逐张表搜一段文字，返回搜到的表名。
func tablesWith(t *testing.T, f *agentBook, text string) []string {
	t.Helper()
	db, names, out := schemaConn(t, f.fixture), []string{}, []string{}
	var raw []byte
	require.NoError(t, db.QueryRow("SELECT json_agg(tablename ORDER BY tablename) FROM pg_tables WHERE schemaname=current_schema()").Scan(&raw))
	require.NoError(t, json.Unmarshal(raw, &names))
	require.Contains(t, names, "hcm_event")
	// 逐张表整行按文字查找，只在测试里这样做。
	for _, name := range names {
		var n int
		require.NoError(t, db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %q t WHERE strpos(t::text,$1)>0`, name), text).Scan(&n))
		if n > 0 {
			out = append(out, name)
		}
	}
	return out
}

// useLine 使用记录的固定写法。
var useLine = regexp.MustCompile(`AGENT_USE token=(\d+) op=([a-z-]+) result=(\d{3}) at=\S+ request=(req-[A-Z0-9]+)\n`)

// TestAgentUseLog 每次请求一行，只有令牌编号、操作名、结果、时间和请求编号。
func TestAgentUseLog(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token := f.issue(t, f.token, "todo:self")
	id := fmt.Sprint(f.rows(t)[0].ID)
	for path, want := range map[string][]string{"todos": {id, "todos", "200"}, "me": {id, "me", "403"}, "token": {id, "token", "200"}, "secret-name": {"0", "other", "404"}} {
		logs := captureLog(t)
		got := f.use(token, path)
		lines := useLine.FindAllStringSubmatch(logs.String(), -1)
		require.Len(t, lines, 1, logs.String())
		require.Equal(t, append(want, got.header.Get("X-Request-Id")), lines[0][1:])
		require.Equal(t, lines[0][0], logs.String()[strings.Index(logs.String(), "AGENT_USE"):])
	}
}

// TestAgentPanic 处理中断时返回系统出错，日志只有类型，不影响后面的请求。
func TestAgentPanic(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	token, logs := f.issue(t, f.token, "todo:self"), captureLog(t)
	f.platform.AgentReads = nil
	f.platform.AgentReads = panicking{}
	refused(t, f.use(token, "todos"), 500, "INTERNAL")
	require.NotContains(t, logs.String(), "synthetic-secret")
	require.Contains(t, logs.String(), "AGENT_PANIC")
	require.Equal(t, 200, f.use(token, "token").code)
}

// TestAgentJournal 签发、本人撤销、管理员撤销各有一条业务记录，写明办理人和令牌编号，不写电脑名字。
func TestAgentJournal(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	c := f.clerk(t, "clerk_a", "directory:org:read")
	f.issue(t, c.token, "todo:self")
	f.issue(t, c.token, "profile:self")
	rows := f.rows(t)
	f.web(c.token, agentRevokePath, object{"id": fmt.Sprint(rows[0].ID), "requestKey": "stop"})
	f.web(f.token, agentAdminRevokePath, object{"userId": c.user, "id": fmt.Sprint(rows[1].ID), "reason": "电脑遗失", "requestKey": "stop"})
	issued, self, admin := f.events(t, agenttoken.ActionIssue), f.events(t, agenttoken.ActionRevokeSelf), f.events(t, agenttoken.ActionRevokeAdmin)
	require.Equal(t, []int{2, 1, 1}, []int{len(issued), len(self), len(admin)})
	// 办理人写账号、成员和代次，与其他业务记录相同。
	who := fmt.Sprintf("%d/%d/%d", c.user, rows[0].MembershipID, rows[0].AccountEpoch)
	require.Equal(t, []string{who, who, fmt.Sprint("agent-token:", rows[0].ID)}, []string{issued[0].ActorKey, self[0].ActorKey, self[0].ObjectKey})
	require.NotEqual(t, who, admin[0].ActorKey)
	require.Equal(t, rows[0].BookID, issued[0].BookID)
	require.JSONEq(t, fmt.Sprintf(`{"tokenId":%d,"userId":%d,"reason":"电脑遗失"}`, rows[1].ID, c.user), string(admin[0].Details))
	for _, one := range append(append(issued, self...), admin...) {
		require.NotContains(t, string(one.Details), "模拟电脑")
	}
}
