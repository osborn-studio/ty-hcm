package server_test

import (
	"crypto/rand"
	"testing"
	"time"
)

// workScenario 通过真实核准目录提供两个独立的组织动作。
func workScenario(t *testing.T) *orgFixture {
	t.Helper()
	x := orgScenario(t)
	c := allocationCase{fixture: x.fixture}
	c.source = c.storeCatalog(t)
	scopes := []object{{"id": "root", "kind": "GROUP", "name": "合成集团", "key": "1"}, {"id": "brand", "kind": "COMPANY", "name": "品牌甲", "key": "2"}}
	items := c.source["items"].([]object)
	for _, code := range []string{"create", "approve", "review", "return", "withdraw", "recover", "audit", "download", "submit", "exception_return"} {
		items = append(items, object{"id": "org." + code, "resource": "organization", "action": code, "name": "组织" + code, "objects": scopes})
	}
	c.source["items"] = items
	c.publish(t)
	return x
}

// workRuleRequest 从当前版本构造固定申请。
func workRuleRequest(t *testing.T, x *orgFixture, target object) object {
	t.Helper()
	r := x.call(t, workflowRoot+"rules", nil, 200)
	if sizeOf(r["scopes"]) != 2 {
		t.Fatal("越界或缺少父组织", r)
	}
	now := time.Now()
	rule := object{"business": "CREATE", "objectId": "brand", "from": now.Add(-time.Hour).Format(time.RFC3339), "until": now.Add(time.Hour).Format(time.RFC3339), "nodes": []object{target}}
	return object{"guard": r["guard"], "rule": rule, "requestKey": rand.Text(), "reason": "合成新增下级审批"}
}

// TestWorkflowPublication 配置独立受理，重放返回原版本，同范围同时段不得重复发布。
func TestWorkflowPublication(t *testing.T) {
	x := workScenario(t)
	target := object{"mode": "MANAGER"}
	q := workRuleRequest(t, x, target)
	path := workflowRoot + "save-rule"
	first := x.call(t, path, q, 200)
	if first["id"] == nil || x.call(t, path, q, 200)["id"] != first["id"] {
		t.Fatal("重复发布")
	}
	q["reason"] = "同号改参"
	x.call(t, path, q, 409)
	x.call(t, path, workRuleRequest(t, x, target), 409)
	x.call(t, path, workRuleRequest(t, x, object{"mode": "PERSON", "personKey": "foreign"}), 400)
	r := x.call(t, workflowRoot+"rules", nil, 200)
	if sizeOf(r["rules"]) != 1 || r["guard"] == q["guard"] {
		t.Fatal("规则发布版本不符")
	}
}
