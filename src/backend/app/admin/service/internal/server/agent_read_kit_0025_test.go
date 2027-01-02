// 四个只读接口的测试替身和公共步骤：身份来自真实登录和选账套，不手填权限。
package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// 四个接口的地址。
const (
	agentMe        = "/agent/v1/me"
	agentTodos     = "/agent/v1/todos"
	agentOrgs      = "/agent/v1/org-units"
	agentPositions = "/agent/v1/positions"
)

// agentFields 每个接口一行资料的全部字段，和接口约定的表完全相等。
var agentFields = map[string]string{
	agentMe:        "jobs linked name",
	agentTodos:     "kind path requiredAction store submittedAt title waiting",
	agentOrgs:      "enabled id kind name parentId",
	agentPositions: "code enabled name org",
}

// agentRequest 测试固定使用的请求编号。
const agentRequest = "req-0025"

// agentJobFields 本人资料里一份工作的全部字段，没有工号。
const agentJobFields = "company department hiredOn position relation status store supervisor"

// errAgentRevoked 令牌一侧在取数以后发现已经撤销时的回答。
var errAgentRevoked = agentaccess.ErrToken

// agentGate 代替令牌一侧：核对真实的网页会话，再在数据库只读快照里执行读取。
type agentGate struct {
	f     *fixture            // 当前环境，共用登录管理器和数据库
	after func() error        // 取完以后的复核，模拟途中被撤销，平时为空
	needs []agentaccess.Scope // 依次要求过的范围
	opts  *sql.TxOptions      // 快照的开法，默认可重复读加只读
	seen  []agentaccess.Grant // 依次交出的身份
}

// Read 本人资料不看账套，其余三项用已选定账套的身份。
func (g *agentGate) Read(r *http.Request, need agentaccess.Scope, read agentaccess.Reader) error {
	g.needs = append(g.needs, need)
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	run := g.book
	if need == agentaccess.ProfileSelf {
		run = g.self
	}
	if err := run(r.Context(), token, read); err != nil {
		return err
	}
	// 读完再复核一次，和正式的令牌一侧相同。
	if g.after != nil {
		return g.after()
	}
	return nil
}

// self 借用网页本人资料的会话入口，得到真实的读取范围。
func (g *agentGate) self(ctx context.Context, token string, read agentaccess.Reader) error {
	_, err := identity.WithProfileSession(ctx, g.f.auth, token, func(ctx context.Context, db *ent.Client, k identity.ProfileScope) (bool, error) {
		return true, read(ctx, db, agentaccess.Grant{Profile: k})
	})
	if errors.Is(err, identity.ErrUnauthenticated) {
		return agentaccess.ErrToken
	}
	return err
}

// book 解析出完整身份后开只读事务，任何写库语句都会被数据库拒绝。
func (g *agentGate) book(ctx context.Context, token string, read agentaccess.Reader) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	a, err := g.f.auth.Resolve(ctx, token)
	if err != nil {
		return agentaccess.ErrToken
	}
	// 默认和正式环境一样，可重复读加只读。
	opts := g.opts
	if opts == nil {
		opts = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	}
	tx, err := g.f.db.Client.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	grant := agentaccess.Grant{Actor: a}
	g.seen = append(g.seen, grant)
	return read(ctx, tx.Client(), grant)
}

// agentView 一套环境里的只读接口入口，整个用例只装配一次。
type agentView struct {
	gate *agentGate   // 身份替身
	http http.Handler // 待测的四个接口
}

// newAgentView 用当前平台服务装配真实的处理程序。
func newAgentView(f *fixture) *agentView {
	g := &agentGate{f: f}
	return &agentView{gate: g, http: service.NewAgentReads(f.platform, g)}
}

// send 用某个人的网页会话发一次请求，返回原始结果。
func (v *agentView) send(f *fixture, r *http.Request) *httptest.ResponseRecorder {
	if f.token != "" {
		r.Header.Set("Authorization", "Bearer "+f.token)
	}
	out := httptest.NewRecorder()
	// 请求编号平时由挂载处放进上下文。
	v.http.ServeHTTP(out, r.WithContext(agentaccess.WithRequestID(r.Context(), agentRequest)))
	return out
}

// get 读取并核对共同规则：格式、不缓存、不超过 2 MB、外壳和请求编号齐全。
func (v *agentView) get(t *testing.T, f *fixture, path string, want int) object {
	t.Helper()
	out := v.send(f, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, want, out.Code, "%s %s", path, out.Body.String())
	require.Equal(t, "application/json", out.Header().Get("Content-Type"))
	require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
	require.LessOrEqual(t, out.Body.Len(), 2<<20)
	var got object
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &got))
	// 成功和失败的外壳不能混用。
	require.Equal(t, want == http.StatusOK, got["ok"])
	key, other := "meta", "error"
	if want != http.StatusOK {
		key, other = other, key
	}
	require.NotContains(t, got, other)
	require.Equal(t, agentRequest, got[key].(object)["requestId"])
	return got
}

// agentSamples 命令行目录里的返回样例，由命令行的测试用真实解析代码再读一遍。
const agentSamples = "../../../../../../cli/oshrm/internal/hr/testdata/agent-read"

// agentVolatile 每次运行都会变的时刻、单据编号和入职日期，写成固定值后才能逐字比较。
var agentVolatile = []struct{ find, put string }{
	{`"(asOf|submittedAt)":"[^"]+"`, `"$1":"2027-01-01T09:30:00+08:00"`}, {`caseId=\d+`, "caseId=1001"}, {`"hiredOn":"[^"]+"`, `"hiredOn":"2026-03-01"`},
}

// sample 接口现在的返回必须和命令行目录里的样例逐字相同。设 AGENT_READ_RECORD=1 时重新录制。
func (v *agentView) sample(t *testing.T, f *fixture, path string) {
	t.Helper()
	got := v.send(f, httptest.NewRequest(http.MethodGet, path, nil)).Body.String() + "\n"
	for _, r := range agentVolatile {
		got = regexp.MustCompile(r.find).ReplaceAllString(got, r.put)
	}
	file := filepath.Join(agentSamples, filepath.Base(path)+".json")
	if os.Getenv("AGENT_READ_RECORD") == "1" {
		require.NoError(t, os.MkdirAll(agentSamples, 0o755))
		require.NoError(t, os.WriteFile(file, []byte(got), 0o644))
	}
	// 刚录下的也照样比较一次，保证样例能复现。
	want, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, string(want), got)
}

// rows 取一整页列表，同时核对每一行的字段和约定完全相等。
func (v *agentView) rows(t *testing.T, f *fixture, path string) []object {
	t.Helper()
	got := v.get(t, f, path+"?page=1&pageSize=100", http.StatusOK)
	rows := agentRows(t, got)
	for _, row := range rows {
		require.Equal(t, agentFields[path], agentKeys(row), path)
	}
	require.EqualValues(t, len(rows), got["meta"].(object)["total"])
	return rows
}

// agentRows 列表必须写成数组，空的也不能是 null。
func agentRows(t *testing.T, got object) []object {
	t.Helper()
	raw, ok := got["data"].([]any)
	require.True(t, ok, "列表缺失 %v", got)
	rows := []object{}
	for _, item := range raw {
		rows = append(rows, item.(object))
	}
	return rows
}

// agentKeys 把字段名排好序连成一行，多一项少一项都会不同。
func agentKeys(row object) string {
	keys := make([]string, 0, len(row))
	for key := range row {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return strings.Join(keys, " ")
}

// agentColumn 取出各行同一项文字，按返回顺序排列。
func agentColumn(rows []object, key string) []any {
	out := []any{}
	for _, row := range rows {
		out = append(out, row[key])
	}
	return out
}
