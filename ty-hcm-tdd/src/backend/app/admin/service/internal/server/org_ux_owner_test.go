package server_test

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"
)

const uxPreview = "enterprise-org/intent/preview"
const uxApply = "enterprise-org/intent/apply"

// uxPolicy 指定合成的政策来源，未核实引用不能等同于零。
func uxPolicy(x *orgFixture, action string, fields ...string) object {
	return object{"tenantId": 1, "bookId": "1", "rootId": 2, "children": true, "action": action, "fields": fields,
		"from": time.Now().Add(-time.Hour), "until": time.Now().Add(time.Hour), "version": "P-1", "evidence": "测试专用独立政策", "approver": "legal-review"}
}

// uxIntent 在历史基线上新增普通部门，使用客户端持有的版本。
func uxIntent(t *testing.T, x *orgFixture) object {
	tree := x.call(t, treeRoute, nil, 200)
	return object{"guardVersion": tree["guardVersion"], "requestKey": rand.Text(), "fields": []string{"name", "code"}, "change": object{
		"action": "CREATE", "kind": "DEPARTMENT", "name": "品牌运营部", "parentId": 2, "code": "HQ-A", "brand": "a", "reason": "扩充运营", "effectiveOn": x.today}}
}

// TestOrgUXOwnerSafeDefault 无政策、第一名下级、缺引用均不能直接生效。
func TestOrgUXOwnerSafeDefault(t *testing.T) {
	x := orgScenario(t)
	q := uxIntent(t, x)
	if got := x.call(t, uxPreview, q, 200); got["route"] != "APPROVAL" || strings.TrimSpace(got["issue"].(string)) == "" {
		t.Fatal(got)
	}
	x.call(t, uxApply, q, 409)
	x.source["policies"] = []object{uxPolicy(x, "CREATE", "name", "code")}
	x.publish(t, x.create("备选店", "other"))
	if x.call(t, uxPreview, q, 200)["route"] != "APPROVAL" {
		t.Fatal("首个下级不得直接创建")
	}
	onlyDirectoryRows(t, x.fixture, "org-units", 3)
}

// uxCertified 声明五类来源均核对过，使用当天没有业务引用的测试企业。
func uxCertified(x *orgFixture) {
	x.source["facts"] = object{"rules": []object{}, "costs": []object{}, "assignments": []object{}, "references": []object{}, "postings": []object{}}
	x.source["policies"] = []object{uxPolicy(x, "CREATE", "name", "code"), uxPolicy(x, "UPDATE", "name"), uxPolicy(x, "UPDATE", "leaderId")}
}

// TestOrgUXOwnerDirect 第二个下级由独立核准政策放行。旧凭证不能跨版本提交。
func TestOrgUXOwnerDirect(t *testing.T) {
	x := orgScenario(t)
	x.open(t)
	uxCertified(x)
	x.publish(t, x.create("其他店", "Z-A"))
	q := uxIntent(t, x)
	x.call(t, uxApply, q, 409)
	if d := x.call(t, uxPreview, q, 200); d["route"] != "DIRECT" || d["policyVersion"] != "P-1" {
		t.Fatal(d)
	}
	onlyDirectoryRows(t, x.fixture, "org-units", 4)
	x.source["policies"].([]object)[0]["version"] = "P-2"
	x.publish(t, x.create("其他店", "Z-A"))
	x.call(t, uxApply, q, 409)
	x.call(t, uxPreview, q, 200)
	id := x.call(t, uxApply, q, 200)["id"]
	if id == nil || x.call(t, uxApply, q, 200)["id"] != id || x.find(t, id, x.today)["node"].(object)["name"] != "品牌运营部" {
		t.Fatal("重放或回读异常")
	}
	uxReplayConflict(t, x, q)
}

// uxReplayConflict 同号不同内容必须拒绝。
func uxReplayConflict(t *testing.T, x *orgFixture, q object) {
	q["change"].(object)["name"] = "意外修改"
	x.call(t, uxApply, q, 409)
	onlyDirectoryRows(t, x.fixture, "org-units", 5)
}

// TestOrgUXOwnerMissing 企业政策齐全，但审批来源未核齐、首个下级和将来日不能直接入库。
func TestOrgUXOwnerMissing(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	if x.call(t, uxPreview, uxIntent(t, x), 200)["route"] != "APPROVAL" {
		t.Fatal("首个下级绕过审批")
	}
	x.open(t)
	q := uxIntent(t, x)
	q["change"].(object)["effectiveOn"] = x.tomorrow
	if x.call(t, uxPreview, q, 200)["route"] != "APPROVAL" {
		t.Fatal("预约绕过审批")
	}
	delete(x.source["facts"].(object), "postings")
	x.publish(t, x.create("续店", "Z-A"))
	if x.call(t, uxPreview, uxIntent(t, x), 200)["route"] != "APPROVAL" {
		t.Fatal("未核清引用")
	}
}

// uxPatch 仅传变化字段，名称与岗位关系不由客户端回填。
func uxPatch(t *testing.T, x *orgFixture, field string, value any) object {
	q := uxIntent(t, x)
	q["fields"] = []string{field}
	q["change"] = object{"action": "UPDATE", "orgId": 2, field: value, "effectiveOn": x.today, "reason": "核对组织变动"}
	return q
}

// TestOrgUXOwnerPatch 显式清空、单字段替换和旧版本保护。
func TestOrgUXOwnerPatch(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	q := uxPatch(t, x, "leaderId", 0)
	x.call(t, uxPreview, q, 400)
	q = uxPatch(t, x, "leaderId", 1)
	if x.call(t, uxPreview, q, 200)["route"] != "DIRECT" {
		t.Fatal("未命中负责人单独核准")
	}
	x.call(t, uxApply, q, 200)
	n := x.find(t, float64(2), x.today)["node"].(object)
	if n["leaderId"] != float64(1) || n["name"] != "品牌甲" || n["code"] != "A" {
		t.Fatal(n)
	}
	x.call(t, uxPreview, uxPatch(t, x, "name", "同日覆盖"), 409)
}

// TestOrgUXOwnerRename 明确单字段改名，拒绝未选中字段与越界账号。
func TestOrgUXOwnerRename(t *testing.T) {
	x := orgScenario(t)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	q := uxPatch(t, x, "name", "品牌东区")
	q["change"].(object)["leaderId"] = 1
	x.call(t, uxPreview, q, 400)
	x.call(t, uxPreview, uxPatch(t, x, "leaderId", 999999), 404)
	q = uxPatch(t, x, "name", "品牌东区")
	if x.call(t, uxPreview, q, 200)["route"] != "DIRECT" {
		t.Fatal("更名未核准")
	}
	x.call(t, uxApply, q, 200)
	if x.find(t, float64(2), x.today)["node"].(object)["name"] != "品牌东区" {
		t.Fatal("新名未生效")
	}
}

// uxFlow 给发起人与独立审核人分开授权，所有测试表单都使用已有流程服务。
func uxFlow(t *testing.T, x *orgFixture, action string) (*fixture, *fixture) {
	c := allocationCase{fixture: x.fixture}
	c.source = c.storeCatalog(t)
	items := c.source["items"].([]object)
	for _, act := range []string{action, "approve", "submit", "withdraw"} {
		target := object{"id": "brand", "kind": "COMPANY", "name": "品牌甲", "key": "2"}
		items = append(items, object{"id": "org." + act, "resource": "organization", "action": act, "name": "组织" + act, "objects": []object{target}})
	}
	c.source["items"] = items
	c.publish(t)
	catalog(t, x.fixture, "hierarchy")
	_, a := workAccount(t, x, "m1", action, "submit", "withdraw")
	_, b := workAccount(t, x, "m2", "approve")
	return a, b
}

// TestOrgUXOwnerFlowRename 无规则先留草稿，独立核准后复用原执行回执。
func TestOrgUXOwnerFlowRename(t *testing.T) {
	x := orgScenario(t)
	a, b := uxFlow(t, x, "update")
	workEvidence(t, "UPDATE")
	q := uxPatch(t, x, "name", "东区公司")
	form := object{"business": "UPDATE", "objectId": "brand", "organization": q["change"], "fields": q["fields"], "guardVersion": q["guardVersion"], "evidenceId": "22"}
	save := object{"action": "SAVE", "requestKey": rand.Text(), "form": form}
	r := a.call(t, workflowRoot+"change", save, 200)
	p := a.call(t, workflowRoot+"preview", workAction(r, "SUBMIT"), 200)
	if r["state"] != "DRAFT" || sizeOf(p["missing"]) == 0 {
		t.Fatal("没有规则仍可审批", p)
	}
	workPublish(t, x, "UPDATE")
	workConfirm(t, a, workAction(r, "SUBMIT"))
	workConfirm(t, b, workStep(workInspect(t, b, r), "APPROVE"))
	end := workConfirm(t, a, workStep(workInspect(t, a, r), "DISPATCH"))
	if end["execution"] != "APPLIED" || x.find(t, float64(2), x.today)["node"].(object)["name"] != "东区公司" {
		t.Fatal("原组织未更新", end)
	}
}
