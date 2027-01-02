// 本人待办：只有等本人处理的，标题固定，不带姓名、工号、单据内容、工资和意见。
package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// agentPending 网页待办页的站内路径。
const agentPending = "/#/app/workbench/pending"

// webPending 网页两个工作台里等本人处理的全部事项，没有权限时按没有处理。
func webPending(t *testing.T, f *fixture) []object {
	t.Helper()
	rows := []object{}
	for _, q := range []struct{ method, path, body string }{
		{http.MethodPost, approvalPath + "desk", `{"tab":"pending","pageSize":100}`},
		{http.MethodGet, workflowRoot + "desk?tab=pending&pageSize=100", ""},
	} {
		// 网页拒绝的人，接口同样不能多给。
		got := webAnswer(t, f, httptest.NewRequest(q.method, "/admin/v1/"+q.path, strings.NewReader(q.body)))
		items, _ := got["items"].([]any)
		for _, item := range items {
			rows = append(rows, item.(object))
		}
	}
	return rows
}

// webAnswer 用本人的网页会话发一次请求，403 时返回空值，其他失败直接报错。
func webAnswer(t *testing.T, f *fixture, r *http.Request) object {
	t.Helper()
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, r)
	if out.Code == http.StatusForbidden {
		return nil
	}
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	var got object
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &got))
	return got
}

// sameTodos 接口和网页逐件对上：件数、门店、要做什么和提交时刻一致，并返回接口的各行。
func (v *agentView) sameTodos(t *testing.T, f *fixture) []object {
	t.Helper()
	rows, web := v.rows(t, f, agentTodos), webPending(t, f)
	require.Len(t, rows, len(web))
	marks := map[string]int{}
	for _, row := range web {
		marks[todoMark(t, row["storeName"], row["requiredAction"], row["submittedAt"])]++
	}
	for _, row := range rows {
		mark := todoMark(t, row["store"], row["requiredAction"], row["submittedAt"])
		// 组织申请和同名核对在网页里没有这几项，由接口补上，另有用例逐项核对。
		if row["kind"] == "组织" || row["kind"] == "同名核对" {
			continue
		}
		require.Positive(t, marks[mark], "网页没有这一件 %v", row)
		marks[mark]--
	}
	return rows
}

// todoMark 把时间换成同一时区再比，接口用账套所在地的时间，网页用世界时间。
func todoMark(t *testing.T, store, action, at any) string {
	t.Helper()
	if at == nil {
		return fmt.Sprint(store, "|", action, "|")
	}
	stamp, err := time.Parse(time.RFC3339, at.(string))
	require.NoError(t, err)
	if store == nil {
		store = ""
	}
	return fmt.Sprint(store, "|", action, "|", stamp.UTC().Format(time.RFC3339))
}

// plainTodos 原样取回待办文字，核对里面没有列出的任何内容。
func (v *agentView) plainTodos(t *testing.T, f *fixture, denied ...string) string {
	t.Helper()
	out := v.send(f, httptest.NewRequest(http.MethodGet, agentTodos, nil)).Body.String()
	for _, word := range append(denied, "content", "opinion", "reason", "submitter", "mployee", "staff", "person", "situation", "progress", "acceptNo", "resultRef", "snapshot", "position") {
		require.NotEmpty(t, word)
		require.NotContains(t, out, word)
	}
	return out
}

// TestAgentRead0025TodoEntry 入职审批只给七项，时间带时区；经办人没有要处理的，返回空列表和 0。
func TestAgentRead0025TodoEntry(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	sent := approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	view := newAgentView(x.fixture)
	rows := view.sameTodos(t, x.checker)
	require.Len(t, rows, 1)
	at := rows[0]["submittedAt"].(string)
	require.True(t, strings.HasSuffix(at, "+08:00"), at)
	require.Equal(t, object{"title": "员工入职", "kind": "入职", "requiredAction": "审批", "store": "一店", "waiting": "审批人",
		"submittedAt": at, "path": fmt.Sprint(agentPending, "?caseId=", sent["caseId"])}, rows[0])
	// 申请人的任何资料和两位办理人的编号都不出现。
	p := x.person
	view.plainTodos(t, x.checker, p.Name, p.Identity, p.Card, p.Phone, p.Login, "m1", "m2")
	view.sample(t, x.checker, agentTodos)
	require.Empty(t, view.sameTodos(t, x.reader))
	// 别人审批完，这一件就不再等他处理。
	v.view(t, v.checker, sent)
	approvalConfirm(t, x.checker, approvalAction(sent, "APPROVE"))
	require.Empty(t, view.sameTodos(t, x.checker))
}

// TestAgentRead0025TodoStore 二店的审批人看不到一店的单据，件数也不计入。
func TestAgentRead0025TodoStore(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: func(items []object) []object {
		items[0]["objects"].([]object)[1]["key"] = "4002"
		return items
	}})
	(&transferEnv{termEnv: &termEnv{approvalEnv: x.approvalEnv}}).receivingOrg(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	other := reviewAgent28(t, x, "m5")
	id := x.db.Client.User.Query().Where(user.Username(other.login["username"].(string))).OnlyIDX(x.ctx)
	q := directRequest(t, x.fixture, id, "GRANT")
	q["itemId"], q["objectId"] = "per.approve", "b"
	grantDocument(t, directApproval(t, x.fixture, q))
	directCommit(t, x.fixture, q)
	// 授权以后重新登录，仍用同一个服务入口。
	web := other.http
	other = perLoginHTTP(t, x.fixture, other.login)
	other.http = web
	approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	view := newAgentView(x.fixture)
	require.Len(t, view.sameTodos(t, x.checker), 1)
	require.Empty(t, view.sameTodos(t, other))
	require.NotContains(t, view.plainTodos(t, other), "一店")
}

// TestAgentRead0025TodoMove 跨店调动先等接收店确认，只写接收店，不写原店和人员。
func TestAgentRead0025TodoMove(t *testing.T) {
	a := submitted48(t)
	view := newAgentView(a.fixture)
	rows := view.sameTodos(t, a.checker)
	require.Len(t, rows, 1)
	require.Equal(t, []any{"员工异动", "调动", "确认接收"}, []any{rows[0]["title"], rows[0]["kind"], rows[0]["requiredAction"]})
	p := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	view.plainTodos(t, a.checker, p.DisplayName, p.PersonNo)
}

// TestAgentRead0025TodoExit 离职待办不带离职原因和最后工作日。
func TestAgentRead0025TodoExit(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.sent52(t)
	view := newAgentView(x.fixture)
	rows := view.sameTodos(t, a.checker)
	require.Len(t, rows, 1)
	require.Equal(t, []any{"员工离职", "离职", "审批", "审批人"}, []any{rows[0]["title"], rows[0]["kind"], rows[0]["requiredAction"], rows[0]["waiting"]})
	view.plainTodos(t, a.checker, x.person.Name, "合同到期", "CONTRACT_END", "合成到期说明", "最后工作日", a.last.Format(time.DateOnly))
}

// TestAgentRead0025TodoCard 银行卡核对没有单据编号，路径只到待办页。
func TestAgentRead0025TodoCard(t *testing.T) {
	c, _, _ := pendingAccess27(t)
	view := newAgentView(c.x.fixture)
	rows := view.sameTodos(t, c.x.checker)
	require.Len(t, rows, 1)
	require.Equal(t, object{"title": "银行卡核对", "kind": "银行卡核对", "requiredAction": "核对银行卡", "store": "", "waiting": "核对人",
		"submittedAt": rows[0]["submittedAt"], "path": agentPending}, rows[0])
	holder := c.x.db.Client.HcmPerPerson.GetX(c.x.ctx, c.person).DisplayName
	view.plainTodos(t, c.x.checker, holder, "0000123412341234", "工商银行", "本人换卡")
}

// TestAgentRead0025TodoName 同名核对不带候选人姓名，提交时间取核对发起的时刻。
func TestAgentRead0025TodoName(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	v := pendingNames28(t, x)
	view := newAgentView(x.fixture)
	rows := view.sameTodos(t, x.checker)
	require.Len(t, rows, 1)
	require.Equal(t, object{"title": "同名核对", "kind": "同名核对", "requiredAction": "核对同名员工", "store": "", "waiting": "核对人",
		"submittedAt": rows[0]["submittedAt"], "path": fmt.Sprint(agentPending, "?caseId=", v.d.CaseID)}, rows[0])
	made := pendingNameReview28(t, x, v.d).CreatedAt
	require.Equal(t, todoMark(t, "", "", made.Format(time.RFC3339)), todoMark(t, "", "", rows[0]["submittedAt"]))
	view.plainTodos(t, x.checker, "待核人员调整")
}

// TestAgentRead0025TodoOldStaff 网页标题带姓名和工号，接口换成固定说法。
func TestAgentRead0025TodoOldStaff(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	view := newAgentView(z.fixture)
	web := webPending(t, z.checker)
	require.Contains(t, web[0]["title"], "0009")
	rows := view.sameTodos(t, z.checker)
	require.Len(t, rows, 1)
	require.Equal(t, []any{"核实原工号", "原工号核实", "核实原工号", "核对人"}, []any{rows[0]["title"], rows[0]["kind"], rows[0]["requiredAction"], rows[0]["waiting"]})
	require.Regexp(t, `^/#/app/workbench/pending\?caseId=[1-9][0-9]*$`, rows[0]["path"])
	view.plainTodos(t, z.checker, z.person.Name, "0009", "当面核对")
}

// TestAgentRead0025TodoOrg 组织申请用组织名称作标题，网页没有办理页，路径为空。
func TestAgentRead0025TodoOrg(t *testing.T) {
	p := workSetup(t)
	p.submit(t)
	view := newAgentView(p.fixture)
	rows := view.sameTodos(t, p.checker)
	require.Len(t, rows, 1)
	require.Equal(t, object{"title": "新门店", "kind": "组织", "requiredAction": "审批", "store": "", "waiting": "审批人",
		"submittedAt": rows[0]["submittedAt"], "path": ""}, rows[0])
	require.NotEmpty(t, rows[0]["submittedAt"])
	view.plainTodos(t, p.checker, "合成新增", "开业证明", "117")
	require.Empty(t, view.sameTodos(t, p.owner))
}

// TestAgentRead0025TodoBatch 一件和十件的查询次数相同，新到旧排列，翻页没有重复和遗漏。
func TestAgentRead0025TodoBatch(t *testing.T) {
	var n atomic.Int32
	limit, counts := int64(20), []int32{}
	x := startFormalWith0037(t, formalOptions0037{Limit: &limit})
	view := newAgentView(x.fixture)
	x.db.Client.Intercept(countNameQueries28(&n))
	for i := range 10 {
		// 每一件用不同的申请人和登录名。
		x.people = i
		v := x.fillFormal0037(t, formalApplicant0037{})
		approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
		n.Store(0)
		view.get(t, x.checker, agentTodos+"?pageSize=100", 200)
		counts = append(counts, n.Load())
	}
	// 数据多十倍，查询次数不变。
	require.Positive(t, counts[0])
	require.Equal(t, counts[0], counts[9], counts)
	t.Logf("一至十件待办的查询次数 %v", counts)
	rows := view.sameTodos(t, x.checker)
	require.Len(t, rows, 10)
	require.Equal(t, rows, view.pages(t, x.checker, agentTodos, 3))
	newestFirst(t, rows)
}

// newestFirst 提交时间从新到旧。
func newestFirst(t *testing.T, rows []object) {
	t.Helper()
	for i := 1; i < len(rows); i++ {
		require.GreaterOrEqual(t, rows[i-1]["submittedAt"], rows[i]["submittedAt"])
	}
}
