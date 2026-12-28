//go:build perlive && darwin

// 独立验收只在分配的本机隔离簇与同版服务上运行。
package server_test

import (
	"strings"
	"testing"
)

// operation0070 将同版 Swagger 操作和独立编写的规范请求配对。
type operation0070 struct {
	row  perRouteRow    // 真实协议方法、路径及消息
	spec acceptanceSpec // 合成参数及无权会话的精确预期
}

// TestPER0070Movement 优先核对第七八批的异动与离职。
func TestPER0070Movement(t *testing.T) {
	specs := map[string]acceptanceSpec{}
	for name, s := range acceptanceMovementSpecs() {
		specs[acceptanceRoot+name] = acceptanceDeny(s.body)
	}
	batch0070(t, specs)
}

// batch0070 复用同一合成经办会话，撤销人员授权后再以原请求核对全部入口。
func batch0070(t *testing.T, specs map[string]acceptanceSpec) {
	guard0070(t)
	ops := operations0070(t, specs)
	f := perFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	c := live0070(t, f, login)
	for _, op := range ops {
		t.Run("初访/"+op.row.rpc, func(t *testing.T) { op.initial(t, c) })
	}
	// 保留普通业务授权，确认同一会话曾有、随后失去人员名册权。
	revoke0070(t, f, id, c)
	for _, op := range ops {
		t.Run("撤权/"+op.row.rpc, func(t *testing.T) { op.replay(t, c) })
	}
}

// operations0070 逐口绑定，拒绝遗漏、重复或只存在于测试的路径。
func operations0070(t *testing.T, specs map[string]acceptanceSpec) []operation0070 {
	t.Helper()
	var ops []operation0070
	for _, row := range swagger0070(t) {
		if spec, ok := specs[row.path]; ok {
			ops = append(ops, operation0070{row, spec})
		}
	}
	if len(ops) == 0 || len(ops) != len(specs) {
		t.Fatal("操作表与同版 OpenAPI 不符")
	}
	return ops
}

// revoke0070 用正式授权、预览、撤销接口和原会话能力回读确认撤权生效。
func revoke0070(t *testing.T, f *fixture, id any, c acceptanceClient) {
	t.Helper()
	user := *f
	user.token = c.token
	grant := perDirect(t, f, id, "roster")
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
	revokeEntry(t, f, id, grant)
	user.call(t, perCapabilitiesPath, nil, 403)

}

// initial 分开断言认证、非法参数和无权结果，解析失败不得算作授权拒绝。
func (op operation0070) initial(t *testing.T, c acceptanceClient) {
	r := acceptanceRoute{op.row.method, op.row.path, strings.TrimPrefix(op.row.path, acceptanceRoot)}
	checkAcceptanceDenial(t, c, r, op.spec)
	checkAcceptanceIllegal(t, c, r, op.spec)
	if op.spec.kind == acceptanceKindEmpty {
		checkAcceptanceUngranted(t, c, r, op.spec)
	}
}

// replay 撤权后原样再送两次，均须重验，不能从缓存恢复业务结果。
func (op operation0070) replay(t *testing.T, c acceptanceClient) {
	route := acceptanceRoute{op.row.method, op.row.path, op.row.rpc}
	for range 2 {
		checkAcceptanceUngranted(t, c, route, op.spec)
	}
}

// TestPER0070Roster 第十批按日查询、签发、下载及核算沿用同一张操作表。
func TestPER0070Roster(t *testing.T) {
	specs := map[string]acceptanceSpec{}
	for name, s := range acceptanceRecordSpecs() {
		if name != "match" && name != "pending" {
			specs[acceptanceRoot+name] = s
		}
	}
	const daily = "/admin/v1/enterprise-personnel-daily/"
	const day = `{"day":"2026-01-01","tab":"ACTIVE"`
	specs[daily+"list"] = acceptanceDeny(day + "}")
	specs[daily+"detail"] = acceptanceDeny(day + `,"snapshot":"s","key":"row"}`)
	specs[daily+"export"] = acceptanceDeny(day + `,"snapshot":"s","requestId":"r","fields":["name"]}`)
	specs[acceptanceRoot+"approvals/desk"] = acceptanceApprovalSpecs()["approvals/desk"]
	specs[acceptanceRoot+"exports/create"] = acceptanceDeny(`{"requestId":"r","kind":"EXPORT","roster":{"day":"2026-01-01","snapshot":"s"},"fields":["name"]}`)
	// 有人员绑定但没有对应的原受理时不可透露该文件是否存在。
	for _, path := range []string{"exports/download", "exports/progress"} {
		key := acceptanceRoot + path
		specs[key] = acceptanceHide(specs[key].body)
	}
	batch0070(t, specs)
}

// TestPER0070Visible 独立进程回读合成任职，核对空页、快照、字段、原单及同会话撤权。
func TestPER0070Visible(t *testing.T) {
	guard0070(t)
	a, source := entryEmployee(t, "4001", "pay1")
	grant := perDirect(t, a.fixture, a.account, "roster")
	c := live0070(t, a.fixture, a.checker.login)
	user := *a.fixture
	user.token = c.token
	q := object{"day": source["arrivalDate"], "staffNo": "0099", "page": 1, "size": 20}
	page := user.call(t, rosterPath+"list", q, 200)
	if sizeOf(page["items"]) != 0 || page["snapshot"] == nil {
		t.Fatal("空名册或快照不符")
	}
	// 命中合成员工后沿原快照取详情。
	q["staffNo"] = "0007"
	page = user.call(t, rosterPath+"list", q, 200)
	checkDaily(t, a, page)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": oneRoster(t, page)["key"]}
	checkDaily(t, a, user.call(t, rosterPath+"detail", target, 200))
	revokeEntry(t, a.fixture, a.account, grant)
	user.call(t, rosterPath+"list", q, 403)
	user.call(t, rosterPath+"detail", target, 403)
}
