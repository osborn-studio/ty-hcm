// 不连数据库就能确定的部分：标题、路径、文字清洗、错误换算和日志。
package agentread

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// openSession 不核令牌的替身，只用来触发读取。
type openSession struct {
	grant agentaccess.Grant // 交给读取的身份
}

// Read 直接执行读取。
func (s openSession) Read(r *http.Request, _ agentaccess.Scope, read agentaccess.Reader) error {
	return read(r.Context(), nil, s.grant)
}

// serveTodos 用给定的待办来源请求一次。
func serveTodos(path string, desk Desk) *httptest.ResponseRecorder {
	grant := agentaccess.Grant{Actor: identity.Actor{SelectionEnabled: true}}
	out := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	New(openSession{grant}, desk).ServeHTTP(out, r.WithContext(agentaccess.WithRequestID(r.Context(), "req-unit")))
	return out
}

// TestTodoNames 标题只有固定说法，不认识的一律写其他事项，绝不透出原标题。
func TestTodoNames(t *testing.T) {
	want := map[string]string{"员工入职": "入职", "入职改期": "入职", "员工异动": "调动", "晋升": "调动", "支援提前结束": "调动",
		"员工离职": "离职", "改离职日期": "离职", "取消离职": "离职", "离职日期延后": "离职", "撤销离职": "离职",
		"姓名证件更正": "资料更正", "身份更正": "资料更正", "合并档案": "资料更正", "撤销误合并": "资料更正",
		"银行卡核对": "银行卡核对", "同名核对": "同名核对"}
	for title, kind := range want {
		row := todo(directory.PendingItem{Kind: "ENTRY", Title: title}, nil)
		require.Equal(t, []string{title, kind}, []string{row.Title, row.Kind})
	}
	// 原工号的网页标题带姓名和工号，组织申请用组织名称。
	old := todo(directory.PendingItem{Kind: "OLD_STAFF", Title: "核实原工号 某人 0009"}, nil)
	require.Equal(t, []string{"核实原工号", "原工号核实"}, []string{old.Title, old.Kind})
	org := todo(directory.PendingItem{Kind: directory.PendingOrg, Title: "新\u202e门店\x07"}, nil)
	require.Equal(t, []string{"新门店", "组织"}, []string{org.Title, org.Kind})
	for _, title := range []string{"核对在职员工名单", "某人的新单据", ""} {
		row := todo(directory.PendingItem{Kind: "ENTRY", Title: title}, nil)
		require.Equal(t, []string{"其他事项", "其他事项"}, []string{row.Title, row.Kind})
	}
}

// TestTodoPath 有编号的人事待办带编号，没有的只到待办页，组织申请没有网页地址。
func TestTodoPath(t *testing.T) {
	require.Equal(t, "/#/app/workbench/pending?caseId=42", todo(directory.PendingItem{Kind: "ENTRY", Title: "员工入职", CaseID: 42}, nil).Path)
	require.Equal(t, "/#/app/workbench/pending", todo(directory.PendingItem{Kind: "CARD", Title: "银行卡核对"}, nil).Path)
	require.Empty(t, todo(directory.PendingItem{Kind: directory.PendingOrg, Title: "新门店", CaseID: 42}, nil).Path)
}

// TestPlainText 控制字符和改变方向的字符去掉，空白并成一个空格，最多 200 字，再洗一遍结果不变。
func TestPlainText(t *testing.T) {
	cases := map[string]string{"一店": "一店", " 一\t店\r\n ": "一 店", "一\x1b[31m店": "一[31m店", "a\u202eb\u200bc\ufeffd": "abcd", "一\u2028店": "一 店",
		"\u0000": "", "坏\xff字": "坏字"}
	for in, want := range cases {
		require.Equal(t, want, plain(in), "%q", in)
		require.Equal(t, want, plain(plain(in)))
	}
	long := plain(strings.Repeat("长", 500))
	require.Equal(t, 200, utf8.RuneCountInString(long))
	require.True(t, strings.HasSuffix(long, "…"))
	require.Equal(t, long, plain(long))
	require.Equal(t, strings.Repeat("长", 200), plain(strings.Repeat("长", 200)))
}

// TestFaults 内部错误换成固定说明，原文一个字都不带出去。
func TestFaults(t *testing.T) {
	cases := map[error]int{directory.ErrForbidden: 403, roles.ErrForbidden: 403, identity.ErrBookForbidden: 403, directory.ErrConflict: 409,
		directory.ErrPageChanged: 409, roles.ErrConflict: 409, identity.ErrUnauthenticated: 401, agentaccess.ErrBusy: 429, errors.New("pq: secret-detail"): 500}
	for err, status := range cases {
		out := serveTodos("/agent/v1/todos", func(context.Context, *ent.Client, identity.Actor) (directory.PendingWork, error) {
			return directory.PendingWork{}, err
		})
		require.Equal(t, status, out.Code, err.Error())
		require.NotContains(t, out.Body.String(), "secret-detail")
	}
}

// TestUnknownFaultLog 不认识的内部错误只记请求编号、接口名和错误类型，原文、参数和人员都不记。
func TestUnknownFaultLog(t *testing.T) {
	buf := catchLog(t)
	out := serveTodos("/agent/v1/todos?page=7", failedDesk(&net.OpError{Op: "synthetic-op", Err: errors.New("synthetic-host synthetic-person")}))
	require.Equal(t, http.StatusInternalServerError, out.Code)
	require.Contains(t, out.Body.String(), `"requestId":"req-unit"`)
	require.NotContains(t, out.Body.String(), "synthetic")
	raw := buf.String()
	require.Equal(t, 1, strings.Count(raw, "\n"), raw)
	for _, want := range []string{"AGENT_READ_FAILED", "【AI只读-待办】", "req-unit", "*net.OpError"} {
		require.Contains(t, raw, want)
	}
	require.NotContains(t, raw, "synthetic")
	require.NotContains(t, raw, "page")
}

// TestKnownFaultLog 认识的错误、参数不对和地址不对都不写日志。
func TestKnownFaultLog(t *testing.T) {
	buf := catchLog(t)
	require.Equal(t, http.StatusForbidden, serveTodos("/agent/v1/todos", failedDesk(directory.ErrForbidden)).Code)
	require.Equal(t, http.StatusBadRequest, serveTodos("/agent/v1/todos?name=x", nil).Code)
	require.Equal(t, http.StatusNotFound, serveTodos("/agent/v1/none", nil).Code)
	require.Empty(t, buf.String())
}

// catchLog 截住本条测试期间的固定日志，结束后还原。
func catchLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf, old := new(bytes.Buffer), log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return buf
}

// failedDesk 取待办时直接报错的替身。
func failedDesk(err error) Desk {
	return func(context.Context, *ent.Client, identity.Actor) (directory.PendingWork, error) {
		return directory.PendingWork{}, err
	}
}

// TestTodoPages 待办按给定顺序切页，时间换成账套所在时区，超过末页是空列表。
func TestTodoPages(t *testing.T) {
	desk := func(context.Context, *ent.Client, identity.Actor) (directory.PendingWork, error) {
		return directory.PendingWork{Zone: "Asia/Shanghai", Items: []directory.PendingItem{
			{Kind: "ENTRY", Title: "员工入职", SubmittedAt: "2026-01-02T20:00:00Z", CaseID: 2}, {Kind: "ENTRY", Title: "员工入职", CaseID: 1}}}, nil
	}
	first := serveTodos("/agent/v1/todos?pageSize=1", desk).Body.String()
	require.Contains(t, first, `"submittedAt":"2026-01-03T04:00:00+08:00"`)
	require.Contains(t, first, `"page":1,"pageSize":1,"total":2,"hasMore":true`)
	second := serveTodos("/agent/v1/todos?pageSize=1&page=2", desk).Body.String()
	require.Contains(t, second, `"submittedAt":""`)
	require.Contains(t, second, `"hasMore":false`)
	last := serveTodos("/agent/v1/todos?page=1000000", desk).Body.String()
	require.Contains(t, last, `"data":[]`)
}
