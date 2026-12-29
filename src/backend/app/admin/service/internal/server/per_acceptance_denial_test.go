// 未登录、无业务授权和会话失效时，逐条区分解析错误与真实拒绝。
package server_test

import (
	"maps"
	"net/http"
	"testing"
)

// TestPERAcceptanceDenialOrder 逐条核对解析顺序：可解析正文才得到真实拒绝，解析错误单独标记。
func TestPERAcceptanceDenialOrder(t *testing.T) {
	e := acceptanceSetup(t)
	for _, r := range acceptanceRoutes(t, e.specs) {
		// 每条路径单独记录各种正文和会话下的实际状态，便于复查解析顺序。
		t.Run(r.name, func(t *testing.T) { checkAcceptanceDenial(t, e.client, r, e.specs[r.name]) })
	}
	acceptanceSummary(t, originalSpecs(t, e.specs))
}

// checkAcceptanceDenial 同一规范正文在未登录时只能得到认证拒绝，换用无业务授权会话按规范类别判定。
func checkAcceptanceDenial(t *testing.T, c acceptanceClient, r acceptanceRoute, s acceptanceSpec) {
	t.Helper()
	base := acceptanceProbe{method: r.method, path: r.path, body: s.body}
	// 正文可解析时服务端先认证，未登录只能是认证拒绝。
	acceptanceWant(t, base, c.send(t, base), acceptanceLoginExpect())
	// 身份覆盖属于业务校验，同样排在认证之后。
	over := base
	over.path += acceptanceOverride
	acceptanceWant(t, over, c.send(t, over), acceptanceLoginExpect())
	checkAcceptanceBroken(t, c, base)
	// 同一正文换用无业务授权的会话，解析错误不计作拒绝。
	granted := base
	granted.session = acceptanceValid
	acceptanceWant(t, granted, c.send(t, granted), s)
}

// checkAcceptanceBroken 核对未登录时的损坏正文：POST 在传输层先解析失败，GET 不绑定正文仍先认证。
func checkAcceptanceBroken(t *testing.T, c acceptanceClient, base acceptanceProbe) {
	t.Helper()
	broken := base
	broken.body = acceptanceBroken
	want := acceptanceLoginExpect()
	// 只有 POST 路径在进入服务前解析正文，此时的 400 是解析错误而非认证拒绝。
	if base.method == http.MethodPost {
		want = acceptanceOf("", http.StatusBadRequest, "CODEC", acceptanceKindParsed)
	}
	acceptanceWant(t, broken, c.send(t, broken), want)
}

// acceptanceSummary 分开核对原 45 条加三项列表、归属原号和异动离职各 7 条，避免不同入口的拒绝类别互相抵消。
func acceptanceSummary(t *testing.T, specs map[string]acceptanceSpec) {
	t.Helper()
	count, added := map[string]int{}, map[string]int{}
	ownership := acceptanceOwnershipSpecs()
	movements := acceptanceMovementSpecs()
	work := map[string]int{}
	// 归属核实和原号核准都需要办理绑定，不能依靠解析错误阻止访问。
	for name, s := range specs {
		if _, ok := movements[name]; ok {
			work[s.kind]++
			continue
		}
		if _, ok := ownership[name]; ok {
			added[s.kind]++
			continue
		}
		count[s.kind]++
	}
	checkAcceptanceCounts(t, count, added, work)
}

// originalSpecs 单独核对九项页面请求，保留原有各组的独立计数。
func originalSpecs(t *testing.T, specs map[string]acceptanceSpec) map[string]acceptanceSpec {
	t.Helper()
	original, group := maps.Clone(specs), map[string]int{}
	// 只从副本中移除已核对的页面入口。
	for name := range acceptancePageSpecs() {
		group[specs[name].kind]++
		delete(original, name)
	}
	// 五项在门店授权处拒绝，四项隐藏原单。
	if group[acceptanceKindDenied] != 5 || group[acceptanceKindHidden] != 4 {
		t.Fatalf("页面入口结果分布 %+v 与验收口径不符", group)
	}
	return original
}

// checkAcceptanceCounts 各组按独立声明的权限结果计数。
func checkAcceptanceCounts(t *testing.T, count, added, work map[string]int) {
	t.Helper()
	if work[acceptanceKindDenied] != 1 || work[acceptanceKindHidden] != 6 {
		t.Fatalf("异动离职结果分布 %+v 与验收口径不符", work)
	}
	t.Logf("无业务授权会话结果分布，原入口 %+v，归属与原号 %+v", count, added)
	if added[acceptanceKindDenied] != 6 || added[acceptanceKindHidden] != 1 {
		t.Fatalf("归属与原号结果分布 %+v 与验收口径不符", added)
	}
	// 分布与评审口径不一致时说明预期表被改动，需要重新评审。
	if count[acceptanceKindDenied] != 33 || count[acceptanceKindHidden] != 2 || count[acceptanceKindParsed] != 7 || count[acceptanceKindEmpty] != 6 {
		t.Fatalf("无权结果分布 %+v 与验收口径不符", count)
	}
}

// TestPERAcceptanceDenialStaleSession 退出后的旧会话访问全部 71 条路径都只能得到认证拒绝。
func TestPERAcceptanceDenialStaleSession(t *testing.T) {
	e := acceptanceSetup(t)
	routes := acceptanceRoutes(t, e.specs)
	acceptanceLogout(t, e.client, e.specs["capabilities"])
	for _, r := range routes {
		// 用退出前的同一会话重放规范请求。
		t.Run(r.name, func(t *testing.T) { checkAcceptanceStale(t, e.client, r, e.specs[r.name]) })
	}
}

// acceptanceLogout 用独立会话真实退出，退出前先确认该会话有效且没有任何业务授权。
func acceptanceLogout(t *testing.T, c acceptanceClient, live acceptanceSpec) {
	t.Helper()
	alive := acceptanceProbe{method: acceptanceMethod("capabilities"), path: acceptanceRoot + "capabilities", session: acceptanceValid}
	// 有效但无业务授权的会话得到授权拒绝；令牌本就失效时这里会是认证拒绝。
	acceptanceWant(t, alive, c.send(t, alive), live)
	out := acceptanceProbe{method: http.MethodPost, path: "/admin/v1/logout", body: acceptanceEmpty, session: acceptanceValid}
	acceptanceWant(t, out, c.send(t, out), acceptanceOf("", http.StatusOK, "", acceptanceKindEmpty))
}

// checkAcceptanceStale 核对退出后的旧会话在任何人员路径上都只能得到真实的认证拒绝。
func checkAcceptanceStale(t *testing.T, c acceptanceClient, r acceptanceRoute, s acceptanceSpec) {
	t.Helper()
	p := acceptanceProbe{method: r.method, path: r.path, body: s.body, session: acceptanceValid}
	acceptanceWant(t, p, c.send(t, p), acceptanceLoginExpect())
}
