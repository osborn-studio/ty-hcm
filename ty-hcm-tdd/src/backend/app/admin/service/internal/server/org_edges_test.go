// 组织治理需要沿用原企业并发保护，历史与原只读目录都不能泄露核准内容。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// TestOrgHistoryDifference 同一门店仅旧编码或旧名称有误时也能看出具体差异。
func TestOrgHistoryDifference(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	path := "合成集团 / 品牌甲 / 测试门店"
	for _, pair := range [][2]string{{"旧编码", "测试门店"}, {"A01", "旧店名"}} {
		x.source["previous"] = []object{{"id": id, "code": pair[0], "name": pair[1], "path": path}}
		x.publish(t, x.create("另店", "A02"))
		v := x.call(t, treeRoute, nil, 200)
		d := v["differences"].([]any)[0].(object)
		before, after := d["before"].(string), d["after"].(string)
		if before == after || !strings.Contains(before, pair[0]) || !strings.Contains(before, pair[1]) || !strings.Contains(after, "A01") || !strings.Contains(after, path) {
			t.Fatal("新旧清册差异不可辨识")
		}
	}
}

// TestOrgHistoryReaders 即使有组织维护权限，缺额外授权不能查到经营事实。
func TestOrgHistoryReaders(t *testing.T) {
	x := orgScenario(t)
	raw, err := os.ReadFile("../orgfacts/testdata/sample.json")
	ensure(t, err)
	data := strings.NewReplacer(`"orgId": 11`, `"orgId": 2`, `"bookId": "9"`, `"bookId": "1"`, "2028-02-01", x.today, "2028-03-01", x.tomorrow).Replace(string(raw))
	x.source["facts"] = json.RawMessage(data)
	x.publish(t, x.create("另店", "A02"))
	v := x.call(t, treeRoute, nil, 200)["facts"].(object)
	if v["pending"] != true || sizeOf(v["parties"]) != 0 {
		t.Fatal("组织授权越权读取经营数据")
	}
	x.source["factReaders"] = []string{"admin-verified"}
	x.publish(t, x.create("另店", "A02"))
	v = x.call(t, treeRoute, nil, 200)["facts"].(object)
	if v["people"] != float64(1) || sizeOf(v["parties"]) < 1 {
		t.Fatal("核准事实丢失", v["issue"])
	}
}

// TestOrgHistoryReservation 新增预约亦保留唯一组织编号，当天的通用目录没有占位行。
func TestOrgHistoryReservation(t *testing.T) {
	x := orgScenario(t)
	c := x.create("预约店", "R")
	c["effectiveOn"] = x.tomorrow
	x.publish(t, c)
	req := x.application(t)
	x.call(t, orgPreview, req, 200)
	id := x.call(t, orgApply, req, 200)["id"]
	onlyDirectoryRows(t, x.fixture, "org-units", 3)
	if x.find(t, id, x.tomorrow)["kind"] != "STORE" {
		t.Fatal("预约未生效")
	}
	x.call(t, treeRoute+"?day=2026-02-30", nil, 400)
	x.call(t, treeRoute+"?day=2000-01-01", nil, 404)
}

// TestOrgHistoryRace 两份核准同时使用原版本，仅第一份能消费。
func TestOrgHistoryRace(t *testing.T) {
	x := orgScenario(t)
	first := x.application(t)
	other := object{"approvalId": first["approvalId"], "guardVersion": first["guardVersion"], "requestKey": rand.Text()}
	results := make(chan int, 2)
	start := make(chan struct{})
	for _, r := range []object{first, other} {
		x.call(t, orgPreview, r, 200)
		msg, err := json.Marshal(r)
		ensure(t, err)
		go func() { <-start; results <- x.postStatus(msg) }()
	}
	close(start)
	a, b := <-results, <-results
	if min(a, b) != 200 || max(a, b) != 409 {
		t.Fatal(a, b)
	}
	onlyDirectoryRows(t, x.fixture, "org-units", 4)
}

// postStatus 并发请求在各自独立的 HTTP 上下文执行。
func (x *orgFixture) postStatus(msg []byte) int {
	req := httptest.NewRequest("POST", "/admin/v1/"+orgApply, bytes.NewReader(msg))
	req.Header.Set("Authorization", "Bearer "+x.token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	x.http.ServeHTTP(rec, req)
	return rec.Code
}

// TestOrgHistoryReject 过期、跨人和同人审批都不能受理。
func TestOrgHistoryReject(t *testing.T) {
	x := orgScenario(t)
	req := x.application(t)
	raw, err := os.ReadFile(os.Getenv("PLAT_ORG_APPROVAL_FILE"))
	ensure(t, err)
	for _, v := range []string{`"applicant":"other"`, fmt.Sprintf(`"applicant":"admin-verified","until":%q`, time.Now().Add(-time.Hour).Format(time.RFC3339))} {
		next := strings.Replace(string(raw), `"applicant":"admin-verified"`, v, 1)
		ensure(t, os.WriteFile(os.Getenv("PLAT_ORG_APPROVAL_FILE"), []byte(next), 0600))
		if sizeOf(x.call(t, treeRoute, nil, 200)["approvals"]) != 0 {
			t.Fatal("越权待办")
		}
		x.call(t, orgPreview, req, 409)
	}
	same := strings.Replace(string(raw), `"approver":"independent"`, `"approver":"admin-verified"`, 1)
	ensure(t, os.WriteFile(os.Getenv("PLAT_ORG_APPROVAL_FILE"), []byte(same), 0600))
	x.call(t, orgPreview, req, 409)
}
