// 0001 固定人员入口清单，并核对三种服务装配及受限名册的实际安全边界。
package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// perInventoryMode 描述一种进程级装配及未登录人员入口的统一预期。
type perInventoryMode struct {
	name       string                    // 装配场景名
	newFixture func(*testing.T) *fixture // 使用独立模式的真实服务夹具
	want       int                       // 未登录请求的预期状态
}

// TestPER0001InventoryModes 逐条核对 40 操作的生成注册、消息及三态真实服务的身份边界。
func TestPER0001InventoryModes(t *testing.T) {
	rows := perInventoryRows(t)
	perRouteDiff(t, "0001生成注册", rows, perRoutesRegister(t))
	modes := []perInventoryMode{
		{name: "目录", newFixture: directoryFixture, want: http.StatusNotFound},
		{name: "整合", newFixture: workspaceFixture, want: http.StatusNotFound},
		{name: "选账", newFixture: bookFixture, want: http.StatusUnauthorized},
	}
	// 每种进程装配都通过真实回环 HTTP 逐口核对。
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) { perInventoryCheckMode(t, rows, mode) })
	}
}

// perInventoryRows 固定总数、路径唯一性和 RPC 唯一性，并对接既有规范正文。
func perInventoryRows(t *testing.T) []perRouteRow {
	t.Helper()
	rows := perRoutesContract()
	if len(rows) != perRoutesTotal || len(perRoutesIndex(rows)) != perRoutesTotal || len(acceptanceBaseSpecs()) != perRoutesTotal {
		t.Fatalf("人员契约总数、唯一路径或规范正文不是 %d 项", perRoutesTotal)
	}
	seen := map[string]bool{}
	// RPC 与路径都必须一一对应，禁止同一路径换名重复计入。
	for _, row := range rows {
		if seen[row.rpc] {
			t.Fatalf("人员契约重复 RPC %s", row.rpc)
		}
		seen[row.rpc] = true
	}
	return rows
}

// perInventoryCheckMode 在一种真实装配中逐一发出全部契约请求。
func perInventoryCheckMode(t *testing.T, rows []perRouteRow, mode perInventoryMode) {
	t.Helper()
	f := mode.newFixture(t)
	if mode.want == http.StatusNotFound {
		perInventoryDirectory(t, f, mode.name)
	}
	client := acceptanceLoopback(t, f.http, f.token)
	// 每条 RPC 独立成子测试，任何单口差异都不会掩盖其他结果。
	for _, row := range rows {
		t.Run(row.rpc, func(t *testing.T) { perInventoryCheckRoute(t, client, row, mode.want) })
	}
}

// perInventoryDirectory 先用有效会话读到用户，再验证通用用户目录不提供人事字段。
func perInventoryDirectory(t *testing.T, f *fixture, mode string) {
	t.Helper()
	f.token = f.call(t, "login", f.login, http.StatusOK)["access_token"].(string)
	page := f.call(t, "users?all=true", nil, http.StatusOK)
	if f.token == "" || sizeOf(page["items"]) == 0 {
		t.Fatal("目录登录或用户列表为空")
	}
	// 账号页与通用目录分开，只有独立目录应当禁用整个账号页。
	if mode == "目录" {
		perContractStatus(t, f, "hcm/accounts", http.StatusNotFound)
	}
	perInventoryUserFields(t, page)
}

// perInventoryUserFields 检查整页的字段名，避免只抽查首行。
func perInventoryUserFields(t *testing.T, page object) {
	t.Helper()
	raw, err := json.Marshal(page)
	ensure(t, err)
	for _, field := range []string{"personKey", "staffNo", "employmentId", "segmentId", "payrollGroup", "salary"} {
		if strings.Contains(string(raw), `"`+field+`":`) {
			t.Fatalf("用户目录出现人事字段 %s", field)
		}
	}
}

// perInventoryCheckRoute 核对无会话响应，再分别验证伪造会话和目录有效会话。
func perInventoryCheckRoute(t *testing.T, client acceptanceClient, row perRouteRow, want int) {
	t.Helper()
	probe := perInventoryProbe(t, row)
	got := client.send(t, probe)
	// 即使路由未注册，外层安全过滤也必须禁止缓存。
	if got.cache != "no-store" {
		t.Fatalf("%s %s 缓存策略为 %q", probe.method, probe.path, got.cache)
	}
	// 选账服务必须对无会话及伪造会话都给出统一身份拒绝。
	if want == http.StatusUnauthorized {
		acceptanceWant(t, probe, got, acceptanceLoginExpect())
		probe.session = acceptanceForged
		acceptanceWant(t, probe, client.send(t, probe), acceptanceLoginExpect())
		return
	}
	perInventoryUnregistered(t, client, probe, got)
}

// perInventoryUnregistered 目录与整合服务在登录前后都不得注册任何人员入口。
func perInventoryUnregistered(t *testing.T, client acceptanceClient, probe acceptanceProbe, got acceptanceReply) {
	t.Helper()
	const want = http.StatusNotFound
	if got.status != want {
		t.Fatalf("%s %s 期望 %d，实际 %d", probe.method, probe.path, want, got.status)
	}
	probe.session = acceptanceValid
	if logged := client.send(t, probe); logged.status != want || logged.cache != "no-store" || logged.raw != got.raw {
		t.Fatalf("%s %s 登录后未保持相同的无路由响应", probe.method, probe.path)
	}
}

// perInventoryProbe 复用既有规范正文，避免把解析失败误作身份拒绝。
func perInventoryProbe(t *testing.T, row perRouteRow) acceptanceProbe {
	t.Helper()
	name := strings.TrimPrefix(row.path, perRoutesPrefix)
	spec, ok := acceptanceBaseSpecs()[name]
	if !ok {
		t.Fatalf("人员契约 %s 缺少规范正文", row.rpc)
	}
	return acceptanceProbe{method: row.method, path: row.path, body: spec.body}
}

// TestPER0001RestrictedRoster 工资组受限入口不得泄露真实员工、组名或门店。
func TestPER0001RestrictedRoster(t *testing.T) {
	a, spec := entryEmployee(t, "4001", "pay2")
	perDirect(t, a.fixture, a.account, "roster")
	compareEntryEmpty(t, a.checker, spec["arrivalDate"])
	perInventoryRestrictedEntry(t, a.checker)
	perInventoryRestrictedMenu(t, a.checker)
	perInventoryRestrictedRoster(t, a.checker, spec["arrivalDate"])
}

// perInventoryRestrictedMenu 已有范围外员工时应提供菜单对，菜单本身不返回员工、门店或工资组。
func perInventoryRestrictedMenu(t *testing.T, f *fixture) {
	t.Helper()
	root := entryRoot(t, f, "1")
	rows, ok := root["children"].([]any)
	if !ok || len(rows) < 2 {
		t.Fatal("受限名册菜单对缺失")
	}
	checkEntryPair(t, rows[len(rows)-2].(object), rows[len(rows)-1].(object))
	perInventoryNoRosterMarkers(t, root)
}

// perInventoryRestrictedEntry 专用入口只暴露最小范围标志，不发布通用名册能力。
func perInventoryRestrictedEntry(t *testing.T, f *fixture) {
	t.Helper()
	out, code := entryGet(t, f, perCapabilitiesPath, "1")
	if code != http.StatusOK || sizeOf(out["items"]) != 0 || sizeOf(out["rosterEntries"]) != 1 {
		t.Fatalf("受限专用入口状态或集合不正确，状态 %d", code)
	}
	row := out["rosterEntries"].([]any)[0].(object)
	if len(row) != 4 || row["action"] != "roster" || row["objectId"] != "a" || row["groupRestricted"] != true || row["until"] == nil {
		t.Fatal("受限专用入口字段或范围标志不正确")
	}
	perInventoryNoRosterMarkers(t, out)
}

// perInventoryRestrictedRoster 空名册和详情拒绝均不得回显受限合成标记。
func perInventoryRestrictedRoster(t *testing.T, f *fixture, day any) {
	t.Helper()
	q := object{"day": day, "staffNo": "0007"}
	page := rosterQuery(t, f, q)
	q["snapshot"] = page["snapshot"]
	// 快照是独立凭据，不纳入业务字段泄露扫描。
	delete(page, "snapshot")
	perInventoryNoRosterMarkers(t, page)
	denied := f.call(t, rosterPath+"detail", object{"query": q, "key": "unknown"}, http.StatusForbidden)
	perInventoryNoRosterMarkers(t, denied)
}

// perInventoryNoRosterMarkers 同时检查通用敏感字段和本场景的合成业务值。
func perInventoryNoRosterMarkers(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	ensure(t, err)
	perContractSafeBody(t, string(raw))
	// 受限员工、工资组和门店原值均不得出现在响应中。
	for _, marker := range []string{"0007", "P0007", "pay1", "pay2", "4001", "合***"} {
		if strings.Contains(string(raw), marker) {
			t.Fatal("响应包含受限合成标记")
		}
	}
}
