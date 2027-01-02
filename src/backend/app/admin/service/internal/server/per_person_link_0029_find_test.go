// 候选员工来自提交人自己的花名册，只给够认人的几项。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// linkDenied 核对状态码和固定原因。
func linkDenied(t *testing.T, f *fixture, path string, in object, want string) {
	t.Helper()
	var code int
	_, err := fmt.Sscanf(want, "%d", &code)
	require.NoError(t, err)
	got := f.call(t, path, in, code)
	require.Equal(t, want, fmt.Sprint(code, " ", got["reason"]))
}

// find 按条件找员工，返回全部行和总数。
func find(t *testing.T, f *fixture, in object) ([]object, string) {
	t.Helper()
	got := f.call(t, linkPath+"/candidates", in, 200)
	list, _ := got["items"].([]any)
	rows := make([]object, 0, len(list))
	for _, v := range list {
		rows = append(rows, v.(object))
	}
	return rows, fmt.Sprint(got["total"])
}

// one 按工号找唯一的员工。
func one(t *testing.T, f *fixture, no string) object {
	t.Helper()
	rows, _ := find(t, f, object{"query": no})
	require.Len(t, rows, 1)
	return rows[0]
}

// names 依次取出一列。
func names(rows []object, key string) []any {
	out := make([]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, r[key])
	}
	return out
}

// TestPERPersonLinkFind T1：只列本人范围内的在职员工，字段固定，能查能分页。
func TestPERPersonLinkFind(t *testing.T) {
	e := newLinkEnv(t)
	today, later := 0, 3
	a := e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	e.hire(t, linkStaff{name: "合成乙", no: "0102", store: 4001, from: -30, until: &later})
	// 已离职、未入职和别的门店的员工都不列出。
	e.hire(t, linkStaff{name: "合成丙", no: "0103", store: 4001, from: -30, until: &today})
	e.hire(t, linkStaff{name: "合成丁", no: "0104", store: 4001, from: 3})
	e.hire(t, linkStaff{name: "合成戊", no: "0105", store: 4002, from: -30})
	rows, total := find(t, e.fixture, object{})
	require.Equal(t, "2", total)
	require.ElementsMatch(t, []any{"0101", "0102"}, names(rows, "staffNo"))
	got := one(t, e.fixture, "0101")
	require.NotEmpty(t, got["ref"])
	delete(got, "ref")
	require.Equal(t, object{"name": "合成甲", "staffNo": "0101", "store": "一店", "position": "一店店员", "selectable": true, "blocked": ""}, got)
	checkLinkPages(t, e)
	// 返回全文没有人员标识和人员编号，每行只有固定的几项，也没有哪一项等于档案编号。
	require.NotContains(t, flat(t, rows), "secret-")
	for _, row := range rows {
		require.Len(t, row, 7)
		for key, v := range row {
			require.NotEqual(t, fmt.Sprint(a), fmt.Sprint(v), key)
		}
	}
}

// checkLinkPages 姓名和工号都能查，分页不重不漏，非法条件拒绝。
func checkLinkPages(t *testing.T, e *linkEnv) {
	t.Helper()
	rows, total := find(t, e.fixture, object{"query": "成乙"})
	require.Equal(t, []any{"合成乙"}, names(rows, "name"))
	require.Equal(t, "1", total)
	first, all := find(t, e.fixture, object{"page": 1, "pageSize": 1})
	next, _ := find(t, e.fixture, object{"page": 2, "pageSize": 1})
	require.Equal(t, "2", all)
	require.ElementsMatch(t, []any{"0101", "0102"}, names(append(first, next...), "staffNo"))
	// 每页超过一百、来源写错、条件过长都不查。
	for _, in := range []object{{"pageSize": 101}, {"source": "FILE"}, {"query": fmt.Sprintf("%0121d", 1)}} {
		linkDenied(t, e.fixture, linkPath+"/candidates", in, "400 PERSON_LINK_INVALID")
	}
}

// TestPERPersonLinkMasked 姓名不能看原文的人照常列出但不带姓名，不能选，也不能用姓名试探。
func TestPERPersonLinkMasked(t *testing.T) {
	// 授权以授出时的目录为准，遮盖须在授予花名册之前配好。
	e := newLinkEnvWith(t, func(items []object) []object {
		for _, item := range linkItems(items) {
			if item["id"] == "per.roster" {
				item["profile"].(object)["fields"].(object)["name"] = []string{"masked"}
			}
		}
		return items
	})
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	got := one(t, e.fixture, "0101")
	require.Equal(t, []any{"", false, "NAME_HIDDEN"}, []any{got["name"], got["selectable"], got["blocked"]})
	rows, _ := find(t, e.fixture, object{"query": "合成甲"})
	require.Empty(t, rows)
	id, _ := e.account(t, "worker_a", "合成甲")
	linkDenied(t, e.fixture, linkPath+"/submit", e.request(t, id, got), "409 PERSON_LINK_PERSON")
}

// TestPERPersonLinkForbidden T13：普通员工、没有花名册范围的管理员都拒绝，不带任何员工资料。
func TestPERPersonLinkForbidden(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	_, login := e.account(t, "worker_a", "合成甲")
	plain := *e.fixture
	plain.token = ""
	linkDenied(t, &plain, linkPath+"/candidates", object{}, "401 SESSION_INVALID")
	worker := directLogin(t, e.fixture, login)
	for _, path := range []string{"/candidates", "/submit", "/approve", "/return", "/withdraw"} {
		linkDenied(t, worker, linkPath+path, object{}, "403 PERSON_LINK_FORBIDDEN")
	}
	linkDenied(t, worker, linkPath, nil, "403 PERSON_LINK_FORBIDDEN")
	// 管理员资格不带来花名册范围。
	e.endRoster(t, 0)
	linkDenied(t, e.fixture, linkPath+"/candidates", object{}, "403 PERSON_LINK_ROSTER")
}

// TestPERPersonLinkList T14：核准名单只列没有档案的人，也要第二个人核对。
func TestPERPersonLinkList(t *testing.T) {
	e := newLinkEnv(t)
	registerPerson(t, "paper-1")
	file := e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	registerPerson(t, e.staffKey(t, file))
	rows, total := find(t, e.fixture, object{"source": "LIST"})
	// 两位管理员已经对上账号，标出来；有档案的人不在名单里。
	require.Equal(t, "3", total)
	require.ElementsMatch(t, []any{"LINKED", "LINKED", ""}, names(rows, "blocked"))
	require.NotContains(t, flat(t, rows), "paper-1")
	picked, _ := find(t, e.fixture, object{"source": "LIST", "query": "合成原人员"})
	id, _ := e.account(t, "worker_a", "合成原人员")
	in := e.request(t, id, picked[0])
	in["source"] = "LIST"
	got := e.call(t, linkPath+"/submit", in, 200)
	require.Empty(t, e.bindings(t, id))
	e.approve(t, got["id"])
	require.Equal(t, "paper-1", e.bindings(t, id)[0].PersonKey)
}

// TestPERPersonLinkListArchived 名单里的人后来建了档案，原申请不能再通过，要改从花名册选。
func TestPERPersonLinkListArchived(t *testing.T) {
	e := newLinkEnv(t)
	registerPerson(t, "paper-1")
	picked, _ := find(t, e.fixture, object{"source": "LIST", "query": "合成原人员"})
	id, _ := e.account(t, "worker_a", "合成原人员")
	in := e.request(t, id, picked[0])
	in["source"] = "LIST"
	got := e.call(t, linkPath+"/submit", in, 200)
	row := e.open(t, e.second)[0]
	e.hire(t, linkStaff{name: "合成原人员", no: "0101", key: "paper-1", store: 4001, from: -30})
	linkDenied(t, e.second, linkPath+"/approve", object{"id": got["id"], "revision": row["revision"]}, "409 PERSON_LINK_PERSON")
	require.Empty(t, e.bindings(t, id))
}
