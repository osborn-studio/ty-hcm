//go:build perlive && darwin

// 独立验收只在分配的本机隔离簇与同版服务上运行。
package server_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// operation0070 将同版 Swagger 操作和独立编写的规范请求配对。
type operation0070 struct {
	row  perRouteRow    // 真实协议方法、路径及消息
	spec acceptanceSpec // 合成参数及无权会话的精确预期
}

// TestPER0070Movement 优先核对第七八批的异动与离职。
func TestPER0070Movement(t *testing.T) { batch0070(t, movement0070()) }

// movement0070 汇总本组已核对的完整路径及合成样本。
func movement0070() map[string]acceptanceSpec {
	specs := map[string]acceptanceSpec{}
	for name, s := range acceptanceMovementSpecs() {
		specs[acceptanceRoot+name] = acceptanceDeny(s.body)
	}
	return specs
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
	p := acceptanceProbe{r.method, r.path, op.spec.body, ""}
	// 公开设密只核受控空请求；其他接口必须完成认证后才能访问。
	if op.row.rpc == "ConsumeActivation" {
		acceptanceWant(t, p, c.send(t, p), op.spec)
	} else {
		acceptanceWant(t, p, c.send(t, p), acceptanceLoginExpect())
	}
	// 本人服务在认证前校验附加参数，其他业务路由先核对会话。
	if op.row.rpc != "ConsumeActivation" {
		override := p
		override.path += acceptanceOverride
		want := acceptanceLoginExpect()
		if strings.Contains(r.path, "/my-entry/") || strings.Contains(r.path, "-entry/") {
			want = acceptanceInvalid("")
		}
		acceptanceWant(t, override, c.send(t, override), want)
	}
	op.parameters(t, c, r)
}

// parameters 传输层损坏正文和合法会话的额外参数单独检查。
func (op operation0070) parameters(t *testing.T, c acceptanceClient, r acceptanceRoute) {
	p := acceptanceProbe{r.method, r.path, op.spec.body, ""}
	checkAcceptanceBroken(t, c, p)
	checkAcceptanceUngranted(t, c, r, op.spec)
	// 这两项由用户管理先行判断，其他入口拒绝额外身份参数。
	if op.row.rpc == "IssueActivation" || op.row.rpc == "ReadActivationResult" {
		p.session = acceptanceValid
		p.path += acceptanceOverride
		acceptanceWant(t, p, c.send(t, p), op.spec)
	} else if op.row.rpc != "ConsumeActivation" {
		checkAcceptanceIllegal(t, c, r, op.spec)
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
func TestPER0070Roster(t *testing.T) { batch0070(t, roster0070()) }

// roster0070 汇总本组已核对的完整路径及合成样本。
func roster0070() map[string]acceptanceSpec {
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
	specs[daily+"reveal"] = acceptanceDeny(`{"target":` + day + `,"snapshot":"s","key":"row"},"item":"salary"}`)
	specs[daily+"export"] = acceptanceDeny(day + `,"snapshot":"s","requestId":"r","fields":["name"]}`)
	specs[acceptanceRoot+"approvals/desk"] = acceptanceApprovalSpecs()["approvals/desk"]
	specs[acceptanceRoot+"exports/create"] = acceptanceDeny(`{"requestId":"r","kind":"EXPORT","roster":{"day":"2026-01-01","snapshot":"s"},"fields":["name"]}`)
	// 有人员绑定但没有对应的原受理时不可透露该文件是否存在。
	for _, path := range []string{"exports/download", "exports/progress"} {
		key := acceptanceRoot + path
		specs[key] = acceptanceHide(specs[key].body)
	}
	return specs
}

// TestPER0070Visible 独立进程回读合成任职，核对空页、快照、字段、原单及同会话撤权。
func TestPER0070Visible(t *testing.T) {
	guard0070(t)
	a, source := entryEmployee(t, "4001", "pay1")
	grant := perDirect(t, a.fixture, a.account, "roster")
	c := live0070(t, a.fixture, a.checker.login)
	user := *a.fixture
	user.token = c.token
	q := empty0070(t, &user, source["arrivalDate"])
	// 服务重启后先重新登录；原业务单据仍须可回读。
	perLabRestart(t, a.fixture)
	user.call(t, "me", nil, 401)
	user.token = perLoginHTTP(t, a.fixture, a.checker.login).token
	userKey := visible0070(t, a, &user, q)
	revokeEntry(t, a.fixture, a.account, grant)
	user.call(t, rosterPath+"list", q, 403)
	user.call(t, rosterPath+"detail", object{"query": q, "key": userKey}, 403)
}

// empty0070 未命中的完整工号只回空列表。
func empty0070(t *testing.T, user *fixture, day any) object {
	t.Helper()
	q := object{"day": day, "staffNo": "0099", "page": 1, "size": 20}
	page := user.call(t, rosterPath+"list", q, 200)
	if sizeOf(page["items"]) != 0 || page["snapshot"] == nil {
		t.Fatal("空名册或快照不符")
	}
	return q
}

// visible0070 命中合成员工后沿原快照取详情。
func visible0070(t *testing.T, a *approvalEnv, user *fixture, q object) any {
	t.Helper()
	q["staffNo"] = "0007"
	page := user.call(t, rosterPath+"list", q, 200)
	checkDaily(t, a, page)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": oneRoster(t, page)["key"]}
	checkDaily(t, a, user.call(t, rosterPath+"detail", target, 200))
	return target["key"]
}

// TestPER0070Entries 跳过前两组与第九批，剩余入口按同一张表逐一核验。
func TestPER0070Entries(t *testing.T) { batch0070(t, other0070(t, false)) }

// TestPER0070Imports 同版导入和启用名单最后单列核对。
func TestPER0070Imports(t *testing.T) { batch0070(t, other0070(t, true)) }

// other0070 与已核组互斥；新路由没有请求样本时禁止默认通过。
func other0070(t *testing.T, imports bool) map[string]acceptanceSpec {
	raw, err := os.ReadFile("testdata/per_0070.json")
	ensure(t, err)
	bodies := map[string]json.RawMessage{}
	ensure(t, json.Unmarshal(raw, &bodies))
	old, moves, roster := acceptanceSpecs(), movement0070(), roster0070()
	specs := map[string]acceptanceSpec{}
	for _, r := range swagger0070(t) {
		isImport := strings.Contains(r.path, "/imports/") || strings.Contains(r.path, "-intake/") || strings.Contains(r.path, "-opening/")
		if imports != isImport || moves[r.path].want != 0 || roster[r.path].want != 0 {
			continue
		}
		// 复用原有审批、草稿、同名及本人入口的请求体。
		s := old[strings.TrimPrefix(r.path, acceptanceRoot)]
		if s.want == 0 {
			s = extra0070(t, r, bodies[r.rpc])
		}
		specs[r.path] = bound0070(r, s)
	}
	return specs
}

// extra0070 合成身份只具有普通业务权限，未派到单据不得得到明细。
func extra0070(t *testing.T, r perRouteRow, raw json.RawMessage) acceptanceSpec {
	body := string(raw)
	if body == "" {
		body = sessionProbe66(t, r).body
	}
	if r.rpc == "ConsumeActivation" {
		return acceptanceInvalid(body)
	}
	if raw == nil && body == acceptanceEmpty {
		t.Fatalf("%s 缺少请求样本", r.rpc)
	}
	return acceptanceDeny(body)
}

// bound0070 已绑定普通账号与旧版管理员不同，明确区分无管理权、对象隐藏与空任务。
func bound0070(r perRouteRow, s acceptanceSpec) acceptanceSpec {
	switch r.rpc {
	case "PersonnelRules", "HandleEntryOwnership":
		return acceptanceDeny(s.body)
	case "ListOldStaff", "ListMyEntries", "ListCardReviews":
		return acceptanceOf(s.body, 200, "", acceptanceKindEmpty)
	case "ReadMyEntryStatus", "ReadProfileCurrent":
		return acceptanceHide(s.body)
	case "ReadProfileBasis", "UploadProfileMaterial", "ChangeProfileIdentity", "RecheckRescheduleExpiry",
		"DecideOldStaff", "ShowOldStaff", "UploadOldStaff", "ViewOldStaff",
		"ReadCardBasis", "ConfirmCard", "ReturnCard", "SubmitCard", "ChangeProfilePhone",
		"PreviewReschedule", "ReadReschedule", "SubmitReschedule":
		return acceptanceOf(s.body, 409, "PER_CONFLICT", acceptanceKindOther)
	}
	return byPath0070(r.path, s)
}

// byPath0070 对共用同一权限顺序的整组入口按路径校验。
func byPath0070(path string, s acceptanceSpec) acceptanceSpec {
	if strings.HasSuffix(path, "/publish") {
		return acceptanceDeny(s.body)
	}
	for _, prefix := range []string{"enterprise-personnel-arrival/", "enterprise-personnel-followup/", "my-entry/"} {
		if strings.HasPrefix(path, "/admin/v1/"+prefix) {
			return acceptanceHide(s.body)
		}
	}
	return s
}
