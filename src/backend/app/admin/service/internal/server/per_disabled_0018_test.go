// 同一服务在升级前准备合成旧稿，重启后核验停用准入和零写入。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// legacySwitch18 只在隔离测试进程创建服务之前设定。
const legacySwitch18 = "PLAT_PER_LEGACY_DISABLED"

// legacyItems18 已分开批准五种办理资格，不以入职权代替异动授权。
func legacyItems18(items []object) []object {
	items = addExitItems(loanItems(items))
	for _, item := range items {
		if item["action"] == "promote" {
			items = append(items, object{"id": "per.resolve", "action": "resolve", "resource": "personnel", "name": "身份更正", "objects": item["objects"], "profile": item["profile"]})
		}
	}
	return items
}

// legacyFixture18 旧稿经办、管理员、无资质账号的登录身份相互独立。
func legacyFixture18(t *testing.T) *approvalEnv {
	t.Helper()
	t.Setenv(legacySwitch18, "")
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, legacyItems18)
	m := entryAt(t, f, "4001", "match", "pending", "regularize", "transfer", "secondment", "exit", "resolve", "upload", "withdraw")
	return approvalChecker(t, m)
}

// cutover18 只重启当前用例的隔离服务并重新登录，旧令牌不带到新服务。
func cutover18(t *testing.T, a *approvalEnv) {
	t.Helper()
	t.Setenv(legacySwitch18, "1")
	restartSwitch18(t, a)
}

// restartSwitch18 按当前环境变量重建隔离服务，三个登录身份均重新取令牌。
func restartSwitch18(t *testing.T, a *approvalEnv) {
	t.Helper()
	restartPersonnel(t, a.fixture)
	a.reader = perLoginHTTP(t, a.fixture, a.reader.login)
	a.checker = perLoginHTTP(t, a.fixture, a.checker.login)
}

// switchedHeader18 携带伪造的停用请求头发送，只返回状态码。
func (f *fixture) switchedHeader18(t *testing.T, path string, q object, value string) int {
	t.Helper()
	body, err := json.Marshal(q)
	ensure(t, err)
	r := httptest.NewRequest(http.MethodPost, "/admin/v1/"+path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set(legacySwitch18, value)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, r)
	return out.Code
}

// TestPER0018SwitchDefault 开关默认关闭。未设置或非 1 的服务端取值都不切换，请求头不能开关，
// 只有创建服务前的 1 才停用，切换后运行中改环境也不重开旧写。
func TestPER0018SwitchDefault(t *testing.T) {
	a := legacyFixture18(t)
	entries := legacyBefore18(t, a)
	probe, target := draftPath+"preview", entries["drafts/preview"]
	for _, value := range []string{"", "0", "true", "01", " 1", "yes"} {
		t.Run("取值_"+value, func(t *testing.T) {
			t.Setenv(legacySwitch18, value)
			restartSwitch18(t, a)
			// 旧预览照常办理，伪造的请求头也不能打开停用。
			a.reader.call(t, probe, target, 200)
			if got := a.reader.switchedHeader18(t, probe, target, "1"); got != 200 {
				t.Fatalf("请求头改变了停用状态，实际 %d", got)
			}
		})
	}
	a.assertSwitch18(t, probe, target)
}

// assertSwitch18 只有服务启动前设置的值 1 生效，运行中不能由请求头撤销。
func (a *approvalEnv) assertSwitch18(t *testing.T, probe string, target object) {
	t.Helper()
	t.Setenv(legacySwitch18, "1")
	restartSwitch18(t, a)
	if out := a.reader.call(t, probe, target, 409); out["reason"] != "PER_LEGACY_DISABLED" {
		t.Fatal("切换后未明确停用", out["reason"])
	}
	// 已创建的服务在运行中改环境或带请求头都不恢复旧写。
	t.Setenv(legacySwitch18, "")
	if got := a.reader.switchedHeader18(t, probe, target, "0"); got != 409 {
		t.Fatalf("运行中恢复了旧写，实际 %d", got)
	}
}

// legacyChanges18 业务动作和路由对应，独立表单不能借同一异动入口旁路。
func legacyChanges18() map[string]object {
	base := object{"objectId": "a", "sourceVersion": "1", "sourceKey": "term-approved", "effectiveOn": time.Now().UTC().Format(time.DateOnly), "requestId": rand.Text()}
	out := map[string]object{"transfers/create": base}
	for path, axis := range map[string]string{"terms/create": "STATUS", "secondments/create": "SECONDMENT", "resolutions/create": "RESOLUTION"} {
		q := maps.Clone(base)
		q["axis"], q["requestId"] = axis, rand.Text()
		out[path] = q
	}
	exit := maps.Clone(base)
	exit["lastDay"] = exit["effectiveOn"]
	delete(exit, "effectiveOn")
	out["exits/create"] = exit
	return out
}

// legacyBefore18 在停用前保存真实草稿。所有发布操作均用服务认可的原始形状。
func legacyBefore18(t *testing.T, a *approvalEnv) map[string]object {
	t.Helper()
	entries := legacyChanges18()
	create := draftCreate()
	got := a.reader.call(t, draftPath+"create", create, 200)
	entries["drafts/create"] = create
	entries["drafts/preview"] = draftTarget(got)
	entries["drafts/save"] = draftSave(got, "staffNo", "0008")
	entries["match"], entries["pending"] = matchRequest(), matchRequest()
	// 为停用后的追踪查询保留独立请求标识。
	entries["pending"]["traceId"] = rand.Text()
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	for _, prefix := range []string{"imports/history", "resolutions", "exits", "secondments", "transfers", "terms", "approvals"} {
		entries[prefix+"/publish"] = rule
	}
	if len(entries) != 17 {
		t.Fatal("缺少停用操作")
	}
	return entries
}

// legacyCounts18 停用路径不能写原单、受理、审计、规则、人员、任务、占用或代次。
func legacyCounts18(t *testing.T, f *fixture) []int64 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	return []int64{int64(db.HcmCommand.Query().CountX(ctx)), int64(db.HcmEvent.Query().CountX(ctx)),
		int64(db.HcmCase.Query().CountX(ctx)), int64(db.HcmRevision.Query().CountX(ctx)), int64(db.HcmTask.Query().CountX(ctx)),
		int64(db.HcmFlowRule.Query().CountX(ctx)), int64(db.HcmPerPerson.Query().CountX(ctx)), int64(db.HcmPerSeat.Query().CountX(ctx)),
		int64(db.HcmPerTaskPool.Query().CountX(ctx)), db.HcmTenantGuard.Query().OnlyX(ctx).Version}
}

// TestPER0018Disabled17 每个入口均检验未登录、无权、已授权，以及新旧状态不变。
func TestPER0018Disabled17(t *testing.T) {
	a := legacyFixture18(t)
	entries := legacyBefore18(t, a)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	for path, q := range entries {
		t.Run(path, func(t *testing.T) {
			actor := a.reader
			if q["change"] != nil {
				// 发布配置由有权管理员调用，避免把普通用户的无权误判成入口停用。
				actor = a.fixture
			}
			checkDisabled18(t, "enterprise-personnel/"+path, q, [2]*fixture{a.checker, actor})
		})
	}
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("停用入口仍有业务或审计写入")
	}
	if a.reader.call(t, draftPath+"read", entries["drafts/preview"], 200)["version"] != "1" {
		t.Fatal("旧稿被修改")
	}
}

// checkDisabled18 无权不泄露停用，合法请求包含明确原因和跟踪号。
func checkDisabled18(t *testing.T, path string, q object, actors [2]*fixture) {
	t.Helper()
	guest := *actors[0]
	guest.token = ""
	guest.call(t, path, q, 401)
	deny := actors[0].call(t, path, q, 403)
	if deny["reason"] != "PER_FORBIDDEN" {
		t.Fatal("无权泄露停用或来源")
	}
	out := actors[1].call(t, path, q, 409)
	if out["reason"] != "PER_LEGACY_DISABLED" || out["metadata"].(object)["traceId"] == "" {
		t.Fatal("缺停用原因或跟踪号", out["reason"])
	}
}
