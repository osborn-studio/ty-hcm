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
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, f, revoke)
	user.call(t, perCapabilitiesPath, nil, 403)
}

// initial 分开断言认证、非法参数和无权结果，解析失败不得算作授权拒绝。
func (op operation0070) initial(t *testing.T, c acceptanceClient) {
	r := acceptanceRoute{op.row.method, op.row.path, strings.TrimPrefix(op.row.path, acceptanceRoot)}
	checkAcceptanceDenial(t, c, r, op.spec)
	checkAcceptanceIllegal(t, c, r, op.spec)
}

// replay 撤权后原样再送两次，均须重验，不能从缓存恢复业务结果。
func (op operation0070) replay(t *testing.T, c acceptanceClient) {
	p := acceptanceProbe{op.row.method, op.row.path, op.spec.body, acceptanceValid}
	for range 2 {
		acceptanceWant(t, p, c.send(t, p), op.spec)
	}
}
