// 入口、名册、详情全程使用实际的业务会话和隔离合成库。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"io"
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

// entryReadBarrier 为本机内存处理器提供可控的空请求体，在完成会话校验后同步。
type entryReadBarrier struct {
	entered chan struct{} // 已进入受控读取
	release chan struct{} // 统一释放
}

// Read 保持请求内容为空，只控制测试时间顺序。
func (b entryReadBarrier) Read([]byte) (int, error) {
	b.entered <- struct{}{}
	<-b.release
	return 0, io.EOF
}

// holdEntry 只在当前测试持有的内存处理器执行，禁用网络。
func holdEntry(f *fixture, b entryReadBarrier, done chan int) {
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/"+perCapabilitiesPath, b)
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("X-Hcm-Personnel-Entry", "1")
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	done <- out.Code
}

// checkEntryLimit 先核实所有名额确已占用，最后确认名额归还。
func checkEntryLimit(t *testing.T, f *fixture) {
	t.Helper()
	gate := entryReadBarrier{make(chan struct{}, 50), make(chan struct{})}
	done := make(chan int, 50)
	defer func() {
		close(gate.release)
		for range 50 {
			if code := <-done; code != 200 {
				t.Errorf("释放后应能读取其余通用能力，状态 %d", code)
			}
		}
	}()
	fillEntryLimit(t, f, gate, done)
	out, code := entryGet(t, f, perCapabilitiesPath, "1")
	if code != 429 || out["reason"] != "PER_BUSY" {
		t.Errorf("满额返回 %d", code)
	}
}

// fillEntryLimit 等待所有合成请求到达受控读取点。
func fillEntryLimit(t *testing.T, f *fixture, gate entryReadBarrier, done chan int) {
	t.Helper()
	// 占满本机测试处理器的五十个名额。
	for range 50 {
		go holdEntry(f, gate, done)
	}
	deadline := time.After(8 * time.Second)
	for range 50 {
		select {
		case <-gate.entered:
		case <-deadline:
			t.Fatal("未达预期容量")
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
