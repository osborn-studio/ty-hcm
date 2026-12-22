// 父子并发改隶按整棵树串行，合并保留被合并组织的历史编号。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"testing"
)

// TestOrgHistoryMerge 同一品牌两家店的合并只记录停用及承接方。
func TestOrgHistoryMerge(t *testing.T) {
	x := orgScenario(t)
	old := x.open(t)
	target := x.commitChange(t, x.create("保留门店", "A02"))
	c := x.create("测试门店", "A01")
	c["orgId"], c["mergeId"], c["action"], c["effectiveOn"] = old, target, "MERGE", x.tomorrow
	x.source["facts"] = uxCheckedFacts()
	if x.commitChange(t, c) != old {
		t.Fatal("合并改变历史编号")
	}
	now := x.find(t, old, x.today)
	later := x.find(t, old, x.tomorrow)
	if now["node"].(object)["status"] != "ON" || later["node"].(object)["status"] != "OFF" || later["mergeId"] != target {
		t.Fatal("合并版本未分离")
	}
	if x.find(t, target, x.tomorrow)["node"].(object)["status"] != "ON" {
		t.Fatal("错误停用承接店")
	}
}

// TestOrgHistoryParentRace 另一个批准若仍引用原父子关系，必须先刷新再办理。
func TestOrgHistoryParentRace(t *testing.T) {
	x := orgScenario(t)
	parent := x.open(t)
	dept := x.create("服务部", "D01")
	dept["parentId"], dept["kind"], dept["brand"] = parent, "DEPARTMENT", ""
	id := x.commitChange(t, dept)
	a, b := x.create("测试门店", "A01"), x.create("服务部", "D01")
	a["parentId"], a["brand"], a["orgId"] = 3, "b", parent
	b["orgId"], b["kind"], b["brand"] = id, "DEPARTMENT", ""
	x.race(t, a, b)
	moved := x.find(t, parent, x.tomorrow)["node"].(object)["parentId"] == float64(3)
	detached := x.find(t, id, x.tomorrow)["node"].(object)["parentId"] == float64(2)
	if moved == detached {
		t.Fatal("父子调整未保持单次提交")
	}
}

// race 两份独立核准件使用同一批输入，避免文件换版干扰版本争用。
func (x *orgFixture) race(t *testing.T, a, b object) {
	for _, c := range []object{a, b} {
		c["effectiveOn"], c["action"] = x.tomorrow, "MOVE"
	}
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, a)
	x.source["approvals"] = append(x.source["approvals"].([]object), object{"applicant": "admin-verified", "approver": "independent", "evidence": "核准调动", "change": b})
	x.publishBoth(t)
	tree := x.call(t, treeRoute, nil, 200)
	x.commitBoth(t, tree, []object{a, b})
}

// publishBoth 同一来源提供完整的两份批准。
func (x *orgFixture) publishBoth(t *testing.T) {
	t.Helper()
	raw, err := json.Marshal([]object{x.source})
	ensure(t, err)
	ensure(t, os.WriteFile(os.Getenv("PLAT_ORG_APPROVAL_FILE"), raw, 0600))
}

// commitBoth 让两个请求竞争同一授权版本。
func (x *orgFixture) commitBoth(t *testing.T, tree object, items []object) {
	t.Helper()
	results := make(chan int, 2)
	start := make(chan struct{})
	for _, c := range items {
		req := object{"approvalId": c["approvalId"], "guardVersion": tree["guardVersion"], "requestKey": rand.Text()}
		x.call(t, orgPreview, req, 200)
		go x.sendAfter(start, results, req)
	}
	close(start)
	left, right := <-results, <-results
	if min(left, right) != 200 || max(left, right) != 409 {
		t.Fatal(left, right)
	}
}

// sendAfter 等两份均已通过预览再并发申请。
func (x *orgFixture) sendAfter(start <-chan struct{}, results chan<- int, req object) {
	msg, err := json.Marshal(req)
	if err != nil {
		results <- 0
		return
	}
	<-start
	results <- x.postStatus(msg)
}
