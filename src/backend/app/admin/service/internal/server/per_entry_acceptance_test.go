// 入口、名册、详情全程使用实际的业务会话和隔离合成库。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// entryEmployee 新建获权范围，员工通过独立经办和审批执行入职。
func entryEmployee(t *testing.T, store, group string) (*approvalEnv, object) {
	t.Helper()
	setup := func(items []object) []object {
		items = rosterItems(items)
		// 只限制名册，原入职、审批和工资组条件不变。
		for _, it := range items {
			if it["id"] == "per.roster" {
				it["objects"] = []object{{"id": "a", "kind": "STORE", "name": "合成店", "key": store, "group": group}}
			}
		}
		return items
	}
	a := approvalAt(t, setup, "4001")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	return a, spec
}

// TestPEREntryAcceptanceVisible 有权工资组经菜单进入，前导零、掩码、人数和详情均按原权核对。
func TestPEREntryAcceptanceVisible(t *testing.T) {
	a, spec := entryEmployee(t, "4001", "pay1")
	perDirect(t, a.fixture, a.account, "roster")
	f := a.checker
	requireEntries(t, f, "a")
	root := entryRoot(t, f, "1")
	children := root["children"].([]any)
	checkEntryPair(t, children[len(children)-2].(object), children[len(children)-1].(object))
	// 首屏只读虚构员工，翻页不得重复。
	q := object{"day": spec["arrivalDate"], "staffNo": "0007", "size": 1}
	page := rosterQuery(t, f, q)
	checkDaily(t, a, page)
	q["snapshot"] = page["snapshot"]
	detail := f.call(t, rosterPath+"detail", object{"query": q, "key": oneRoster(t, page)["key"]}, 200)
	checkDaily(t, a, detail)
	q["page"] = 2
	if next := rosterQuery(t, f, q); sizeOf(next["items"]) != 0 || next["total"] != page["total"] {
		t.Fatal("翻页重漏")
	}
}

// TestPEREntryAcceptanceOutside 工号在其他范围与合法不存在的编号不可区分。
func TestPEREntryAcceptanceOutside(t *testing.T) {
	for _, limit := range [][2]string{{"4001", "pay2"}, {"4002", "pay1"}} {
		t.Run(limit[0]+limit[1], func(t *testing.T) {
			a, spec := entryEmployee(t, limit[0], limit[1])
			// 先用现有二店夹具装配核算范围，再走原权限申请流程。
			if limit[0] == "4002" {
				(&transferEnv{termEnv: &termEnv{approvalEnv: a}}).receivingOrg(t)
			}
			perDirect(t, a.fixture, a.account, "roster")
			requireEntries(t, a.checker, "a")
			compareEntryEmpty(t, a.checker, spec["arrivalDate"])
			// 汇总开账不授予访问资格，选账失败后原受限范围不变。
			book := payrollSummaryBook(t, a, spec)
			a.checker.call(t, "books/select", object{"bookId": book}, 403)
			compareEntryEmpty(t, a.checker, spec["arrivalDate"])
		})
	}
}

// compareEntryEmpty 核全部业务返回字段，仅排除每次请求独立产生的快照。
func compareEntryEmpty(t *testing.T, f *fixture, day any) {
	t.Helper()
	q := object{"day": day, "staffNo": "0007"}
	page := rosterQuery(t, f, q)
	unknown := rosterQuery(t, f, object{"day": day, "staffNo": "9999"})
	q["snapshot"] = page["snapshot"]
	f.call(t, rosterPath+"detail", object{"query": q, "key": "unknown"}, 403)
	delete(page, "snapshot")
	delete(unknown, "snapshot")
	if !reflect.DeepEqual(page, unknown) || sizeOf(page["items"]) != 0 {
		t.Fatal("范围外与不存在结果可区分")
	}
	// 总数、人数、雇佣与分段都必须为零。
	for _, k := range []string{"total", "people", "employments", "segments"} {
		if page[k] != float64(0) {
			t.Fatalf("空名册统计不正确 %s", k)
		}
	}
}

// TestPEREntryAcceptanceRenew 换会话、冲突、撤权与满额均保留原错误分类。
func TestPEREntryAcceptanceRenew(t *testing.T) {
	a, spec := entryEmployee(t, "4001", "pay1")
	grant := perDirect(t, a.fixture, a.account, "roster")
	staff := a.checker
	q := object{"day": spec["arrivalDate"]}
	page := rosterQuery(t, staff, q)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": oneRoster(t, page)["key"]}
	checkEntrySession(t, staff, target)
	entryRoot(t, staff, "1")
	revokeEntry(t, a.fixture, a.account, grant)
	staff.call(t, rosterPath+"detail", target, 403)
	if !reflect.DeepEqual(entryRoot(t, staff), entryRoot(t, staff, "1")) {
		t.Fatal("撤权后路由未收起")
	}
	// 以单独核准的通用能力观察容量归还，不再授予名册。
	perDirect(t, a.fixture, a.account, "match")
	checkEntryLimit(t, staff)
}

// checkEntrySession 另一次真实登录不能取用旧窗口的快照。
func checkEntrySession(t *testing.T, staff *fixture, target object) {
	t.Helper()
	other := perLoginHTTP(t, staff, staff.login)
	other.call(t, rosterPath+"detail", target, 409)
	other.call(t, rosterPath+"list", object{"day": "invalid"}, 400)
}

// holdAccounts 锁住账号表，请求占住名额后停在核对身份这一步。正文由最外层先收完，慢慢发正文占不住名额。
func holdAccounts(t *testing.T, f *fixture) (release func()) {
	t.Helper()
	tx, err := schemaConn(t, f).Begin()
	ensure(t, err)
	// 收尾时重复放开没有影响，失败退出也不会留下锁。
	t.Cleanup(func() { _ = tx.Rollback() })
	_, err = tx.Exec("LOCK TABLE sys_users IN ACCESS EXCLUSIVE MODE")
	ensure(t, err)
	return func() { ensure(t, tx.Rollback()) }
}

// callEntry 读一次通用能力，把原始应答交回主测试检查。
func callEntry(f *fixture, done chan *httptest.ResponseRecorder) {
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/"+perCapabilitiesPath, nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("X-Hcm-Personnel-Entry", "1")
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	done <- out
}

// checkEntryLimit 五十一个请求一起来，正好一个立即被拒，其余五十个放开后都成功。
func checkEntryLimit(t *testing.T, f *fixture) {
	t.Helper()
	const limit = 50
	release := holdAccounts(t, f)
	done := make(chan *httptest.ResponseRecorder, limit+1)
	for range limit + 1 {
		go callEntry(f, done)
	}
	// 名额没有占满时没有人会先回来。
	select {
	case out := <-done:
		if out.Code != 429 || !strings.Contains(out.Body.String(), "PER_BUSY") {
			t.Errorf("满额返回 %d", out.Code)
		}
	case <-time.After(5 * time.Second):
		t.Error("名额没有占满")
	}
	release()
	// 名额归还后，其余请求都要办完。
	for range limit {
		if out := <-done; out.Code != 200 {
			t.Errorf("释放后应能读取其余通用能力，状态 %d", out.Code)
		}
	}
}

// TestPEREntryAcceptanceCompatibility 由本轮回环服务交叉核实新旧、代理剥头和回退。
func TestPEREntryAcceptanceCompatibility(t *testing.T) {
	f := entryUser(t, perFixture(t))
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	// 同一会话依次使用旧、新和回退后的原始传输。
	for _, path := range []string{"routes", perCapabilitiesPath} {
		old := entryNetwork(t, srv, f, path)
		current := entryNetwork(t, srv, f, path+"#v1")
		rollback := entryNetwork(t, srv, f, path)
		if !reflect.DeepEqual(old, rollback) || reflect.DeepEqual(old, current) {
			t.Fatalf("响应版本或回退不符 %s", path)
		}
	}
}

// entryNetwork 使用相同端点，版本开关只转成请求头，不把标记附加到实际地址。
func entryNetwork(t *testing.T, srv *httptest.Server, f *fixture, mode string) object {
	t.Helper()
	path, v1 := strings.CutSuffix(mode, "#v1")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/admin/v1/"+path, nil)
	ensure(t, err)
	req.Header.Set("Authorization", "Bearer "+f.token)
	if v1 {
		req.Header.Set("X-Hcm-Personnel-Entry", "1")
	}
	resp, err := srv.Client().Do(req)
	ensure(t, err)
	defer cleanup.Finish(resp.Body.Close)
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("回环请求失败 %d", resp.StatusCode)
	}
	var out object
	ensure(t, json.NewDecoder(resp.Body).Decode(&out))
	return out
}
