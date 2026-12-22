// 企业目录正式变更必须按稳定号、受理号和独立核准人回查。
package server_test

import (
	"crypto/rand"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
)

// uxMoveSeed 为同一品牌两个合成门店分别提供操作和接收资格。
func uxMoveSeed(t *testing.T, act string) *orgFixture {
	x := workBaseline(t, true)
	db := x.db.Client
	id := db.OrgUnit.Create().SetTenantID(1).SetParentID(2).SetName("承接店").SetCode("S02").SetType("COMPANY").SaveX(viewer.NewSystemViewerContext(t.Context())).ID
	x.source["baseline"] = append(x.source["baseline"].([]object), object{"id": id, "kind": "STORE", "code": "S02", "brand": "a"})
	x.publish(t, x.create("测试门店", "A01"))
	c := allocationCase{fixture: x.fixture}
	c.source = c.storeCatalog(t)
	items := c.source["items"].([]object)
	for _, key := range []string{strings.ToLower(act), "submit", "approve", "withdraw", "create"} {
		n := object{"id": "brand", "kind": "STORE", "name": "合成门店", "key": "4"}
		if key == "create" {
			n = object{"id": "dest", "kind": "STORE", "name": "承接店", "key": "5"}
		}
		items = append(items, object{"id": "org." + key, "resource": "organization", "action": key, "name": "组织" + key, "objects": []object{n}})
	}
	c.source["items"] = items
	c.publish(t)
	catalog(t, x.fixture, "org-risk")
	return x
}

// uxClose 承接门店与来源同属于一个企业，原单同号只办理一次。
func uxClose(t *testing.T, x *orgFixture, act string) object {
	tree := x.call(t, treeRoute, nil, 200)
	a := object{"action": act, "orgId": 4, "reason": "调整营业网点", "effectiveOn": x.today}
	if act == "MERGE" {
		a["mergeId"] = 5
	}
	form := object{"business": act, "objectId": "brand", "guardVersion": tree["guardVersion"], "organization": a, "evidenceId": "22"}
	return object{"action": "SAVE", "form": form, "requestKey": rand.Text()}
}

// uxRiskPair 凭正式授权发起和核准关闭。
func uxRiskPair(t *testing.T, x *orgFixture, act string) (*fixture, *fixture) {
	workEvidence(t, act)
	id, a := workAccount(t, x, "m1", strings.ToLower(act), "submit", "withdraw")
	_, b := workAccount(t, x, "m2", "approve")
	workPublish(t, x, act)
	if act == "MERGE" {
		a.call(t, workflowRoot+"change", uxClose(t, x, act), 403)
		grant := directRequest(t, x.fixture, id, "GRANT")
		grant["itemId"], grant["objectId"] = "org.create", "dest"
		directCommit(t, x.fixture, grant)
	}
	return a, b
}

// TestOrgUXChangeClose 合并只归档原号，不删除或转移授权。
func TestOrgUXChangeClose(t *testing.T) {
	for _, act := range []string{"DISABLE", "MERGE"} {
		t.Run(act, func(t *testing.T) {
			x := uxMoveSeed(t, act)
			uxCertified(x)
			x.publish(t, x.create("测试门店", "A01"))
			id := float64(5)
			a, b := uxRiskPair(t, x, act)
			workThrough(t, a, b, uxClose(t, x, act))
			n := x.find(t, float64(4), x.today)
			if n["node"].(object)["status"] != "OFF" || act == "MERGE" && n["mergeId"] != id {
				t.Fatal("历史未保留", n)
			}
			if x.find(t, float64(4), x.source["baselineOn"].(string))["node"].(object)["status"] != "ON" {
				t.Fatal("旧组织被改动")
			}
		})
	}
}

// TestOrgUXChangeMissing 缺引用源时草稿依旧可见，不能误称无影响。
func TestOrgUXChangeMissing(t *testing.T) {
	x := uxMoveSeed(t, "DISABLE")
	a, _ := uxRiskPair(t, x, "DISABLE")
	r := a.call(t, workflowRoot+"change", uxClose(t, x, "DISABLE"), 200)
	q := workAction(r, "SUBMIT")
	p := a.call(t, workflowRoot+"preview", q, 200)
	if sizeOf(p["missing"]) == 0 {
		t.Fatal("缺少引用来源仍可执行")
	}
	q["proof"] = p["proof"]
	a.call(t, workflowRoot+"change", q, 400)
}

// uxCheckedFacts 仅限隔离样本，五个来源各自已核对为无引用。
func uxCheckedFacts() object {
	return object{"rules": []object{}, "costs": []object{}, "assignments": []object{}, "references": []object{}, "postings": []object{}}
}

// TestOrgUXChangeLegacyMissing 旧外部核准也不能以未接通来源代替零引用。
func TestOrgUXChangeLegacyMissing(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	c := x.create("测试门店", "A01")
	c["action"], c["orgId"], c["effectiveOn"] = "DISABLE", id, x.tomorrow
	delete(x.source, "facts")
	x.publish(t, c)
	x.call(t, orgPreview, x.application(t), 409)
}

// TestOrgUXChangeGuards 拒绝根、改隶自身、无承接组织、跨企业编号与旧版本覆盖。
func TestOrgUXChangeGuards(t *testing.T) {
	x := uxMoveSeed(t, "DISABLE")
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, x.create("测试门店", "A01"))
	q := uxIntent(t, x)
	delete(q, "fields")
	c := object{"action": "DISABLE", "orgId": 1, "reason": "撤销", "effectiveOn": x.today}
	q["change"] = c
	x.call(t, uxPreview, q, 400)
	c["orgId"], c["action"], c["parentId"] = 4, "MOVE", 4
	x.call(t, uxPreview, q, 409)
	delete(c, "parentId")
	c["action"] = "MERGE"
	x.call(t, uxPreview, q, 400)
	c["mergeId"] = 9876
	x.call(t, uxPreview, q, 409)
	c["mergeId"] = 5
	if x.call(t, uxPreview, q, 200)["route"] != "APPROVAL" {
		t.Fatal("合并未走审批")
	}
	x.call(t, uxApply, q, 409)
}

// TestOrgUXChangePending 同一组织在审批中时第二张单只能保留草稿。撤回后重新预览。
func TestOrgUXChangePending(t *testing.T) {
	x := uxMoveSeed(t, "DISABLE")
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, x.create("测试门店", "A01"))
	a, _ := uxRiskPair(t, x, "DISABLE")
	r := a.call(t, workflowRoot+"change", uxClose(t, x, "DISABLE"), 200)
	workConfirm(t, a, workAction(r, "SUBMIT"))
	second := a.call(t, workflowRoot+"change", uxClose(t, x, "DISABLE"), 200)
	q := workAction(second, "SUBMIT")
	if sizeOf(a.call(t, workflowRoot+"preview", q, 200)["missing"]) == 0 {
		t.Fatal("在途申请未阻断")
	}
	workConfirm(t, a, workStep(workInspect(t, a, r), "WITHDRAW"))
	workConfirm(t, a, q)
}
