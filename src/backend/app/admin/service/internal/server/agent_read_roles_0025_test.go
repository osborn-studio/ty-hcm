// 同一个人在网页和接口看到的逐项对比：接口只能相同或更少，读取前后数据库一个字都不变。
package server_test

import (
	"bytes"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// webRead 读取网页接口，403 时返回空值，其他状态都算失败。
func webRead(t *testing.T, f *fixture, path string) object {
	t.Helper()
	return webAnswer(t, f, httptest.NewRequest(http.MethodGet, "/admin/v1/"+path, nil))
}

// compare 一个人的四项内容逐项对比，返回接口的待办。
func (v *agentView) compare(t *testing.T, f *fixture) []object {
	t.Helper()
	v.sameProfile(t, f)
	v.sameOrgs(t, f)
	v.samePositions(t, f)
	// 没有待办查看资格的人网页也是 403，接口同样拒绝。
	if webRead(t, f, workflowRoot+"desk?tab=pending") == nil {
		v.get(t, f, agentTodos, http.StatusForbidden)
		return nil
	}
	return v.sameTodos(t, f)
}

// sameProfile 本人资料除工号以外逐项相同，网页拒绝的人接口也拒绝。
func (v *agentView) sameProfile(t *testing.T, f *fixture) {
	t.Helper()
	web := webRead(t, f, "hcm/my-profile")
	if web == nil {
		v.get(t, f, agentMe, http.StatusForbidden)
		return
	}
	// 网页比接口多一项工号，去掉以后逐项相同。
	got := v.get(t, f, agentMe, http.StatusOK)["data"].(object)
	require.Equal(t, agentFields[agentMe], agentKeys(got))
	jobs, _ := web["jobs"].([]any)
	require.Len(t, got["jobs"], len(jobs))
	for i, raw := range jobs {
		job := raw.(object)
		delete(job, "staffNo")
		require.Equal(t, agentJobFields, agentKeys(got["jobs"].([]any)[i].(object)))
		require.Equal(t, job, got["jobs"].([]any)[i])
	}
	require.Equal(t, []any{web["linked"], web["name"]}, []any{got["linked"], got["name"]})
}

// sameOrgs 组织编号、名称和上级与网页的可见树逐个相同，没有登记版本时和旧目录相同。
func (v *agentView) sameOrgs(t *testing.T, f *fixture) {
	t.Helper()
	web := webRead(t, f, visibleTree)
	if web == nil {
		v.get(t, f, agentOrgs, http.StatusForbidden)
		return
	}
	if web["managed"] != true {
		web = f.call(t, "org-units?all=true", nil, http.StatusOK)
	}
	// 件数和每一项都要相同，不多也不少。
	want := webNodes(web)
	rows := v.rows(t, f, agentOrgs)
	require.Len(t, rows, len(want))
	for _, row := range rows {
		require.True(t, want[fmt.Sprint(row["id"], "|", row["parentId"], "|", row["name"])], "网页没有这个组织 %v", row)
	}
}

// webNodes 网页可见树和旧目录的结构不同，统一成编号、上级和名称。
func webNodes(web object) map[string]bool {
	items, _ := web["items"].([]any)
	want := map[string]bool{}
	for _, raw := range items {
		node := raw.(object)
		if inner, ok := node["node"].(object); ok {
			node = inner
		}
		// 网页没有上级时写 0，接口写空。
		parent := node["parentId"]
		if parent == 0.0 {
			parent = nil
		}
		want[fmt.Sprint(node["id"], "|", parent, "|", node["name"])] = true
	}
	return want
}

// samePositions 岗位都能在网页岗位页找到，网页拒绝的人接口也拒绝。
func (v *agentView) samePositions(t *testing.T, f *fixture) {
	t.Helper()
	web := webRead(t, f, "positions?all=true")
	if web == nil {
		v.get(t, f, agentPositions, http.StatusForbidden)
		return
	}
	items, _ := web["items"].([]any)
	want := map[string]bool{}
	for _, raw := range items {
		row := raw.(object)
		want[fmt.Sprint(row["code"], "|", row["name"], "|", row["status"] == "ON")] = true
	}
	// 接口给出的每个岗位，网页上也要有。
	rows := v.rows(t, f, agentPositions)
	require.LessOrEqual(t, len(rows), len(want))
	for _, row := range rows {
		require.True(t, want[fmt.Sprint(row["code"], "|", row["name"], "|", row["enabled"])], "网页没有这个岗位 %v", row)
	}
}

// TestAgentRead0025Roles 店长、人事、审批人、普通员工、只管到岗的人和系统管理员，在审批前、到岗前、入职后各比一次。
func TestAgentRead0025Roles(t *testing.T) {
	e := roleBase63(t)
	view := newAgentView(e.x.fixture)
	people := map[string]*fixture{"系统管理员": e.x.fixture, "人事": e.x.reader, "审批人": e.x.checker,
		"只管到岗": reviewAgent28(t, e.x, "m4", "execute", "entry"), "店长": reviewAgent28(t, e.x, "m5", "storeView"), "普通员工": reviewAgent28(t, e.x, "m6")}
	// 审批前只有审批人有待办。
	own := e2eDesk(t, e.x.reader, "mine", e.caseID)
	approvalConfirm(t, e.x.reader, approvalAction(own, "SUBMIT"))
	view.stage(t, people, map[string]int{"审批人": 1})
	e.approved = e.approveEntry(t, e.x.checker)
	// 审批后轮到能办理到岗的人。
	view.stage(t, people, nil)
	finishRole63(t, &e)
	view.stage(t, people, nil)
	self := e2eGuest(e.x.fixture)
	self.token = e.token
	view.onlyProfile(t, self)
}

// onlyProfile 入职专用的登录能看自己的资料，业务内容和网页一样打不开。令牌缺少范围时的 403 由令牌一侧核对。
func (v *agentView) onlyProfile(t *testing.T, self *fixture) {
	t.Helper()
	v.sameProfile(t, self)
	data := v.get(t, self, agentMe, http.StatusOK)["data"].(object)
	require.Equal(t, true, data["linked"])
	require.Len(t, data["jobs"], 1)
	v.sample(t, self, agentMe)
	for _, path := range []string{agentTodos, agentOrgs, agentPositions} {
		v.get(t, self, path, http.StatusUnauthorized)
	}
}

// stage 每种人各比一遍，给出件数的再核对件数。
func (v *agentView) stage(t *testing.T, people map[string]*fixture, want map[string]int) {
	t.Helper()
	for _, name := range slices.Sorted(maps.Keys(people)) {
		rows := v.compare(t, people[name])
		t.Logf("%s 待办 %d 件", name, len(rows))
		if want != nil {
			require.Len(t, rows, want[name], name)
		}
	}
}

// TestAgentRead0025ReadOnly 四个接口在只读事务里都能读完，前后每张表的内容摘要相同。
func TestAgentRead0025ReadOnly(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	view := newAgentView(x.fixture)
	before := tableDigest(t, x.fixture)
	// 被拒绝的读取同样不能留下记录。
	for _, f := range []*fixture{x.fixture, x.reader, x.checker} {
		for _, path := range []string{agentMe, agentTodos, agentOrgs, agentPositions} {
			out := view.send(f, httptest.NewRequest(http.MethodGet, path, nil))
			require.Contains(t, []int{200, 403}, out.Code, out.Body.String())
		}
	}
	require.Equal(t, before, tableDigest(t, x.fixture))
	require.NotEmpty(t, before)
}

// tableDigest 一条语句算出当前测试模式里每张表的行数和内容摘要。
func tableDigest(t *testing.T, f *fixture) []string {
	t.Helper()
	db, schema := guardDB14(t, f)
	var query string
	// 先由数据库拼出合并语句，再执行一次，不逐表往返。
	err := db.QueryRowContext(t.Context(), `SELECT string_agg(format('SELECT %L || '':'' || count(*) || '':'' || coalesce(md5(string_agg(x::text, chr(10) ORDER BY x::text)), '''') FROM %I.%I x',
		table_name, table_schema, table_name), ' UNION ALL ') FROM information_schema.tables WHERE table_schema = $1 AND table_type = 'BASE TABLE'`, schema).Scan(&query)
	require.NoError(t, err)
	rows, err := db.QueryContext(t.Context(), query)
	require.NoError(t, err)
	out := []string{}
	for rows.Next() {
		var line string
		require.NoError(t, rows.Scan(&line))
		out = append(out, line)
	}
	// 表的先后不固定，排好再比较。
	require.NoError(t, rows.Err())
	slices.Sort(out)
	return out
}

// TestAgentRead0025Log 正常读取、被拒绝和参数不对都不写日志，运行日志由挂载处统一记。
func TestAgentRead0025Log(t *testing.T) {
	x := startFormal0037(t)
	view, buf, old := newAgentView(x.fixture), new(bytes.Buffer), log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	view.get(t, x.checker, agentTodos, 200)
	view.get(t, x.checker, agentPositions, 403)
	view.get(t, x.checker, agentTodos+"?name=synthetic-name", 400)
	require.NotContains(t, buf.String(), "AI只读")
	require.NotContains(t, buf.String(), "synthetic-name")
}
