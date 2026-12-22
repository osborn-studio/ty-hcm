package server_test

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// workBaseline 独立用例只保留已核准根组织或指定门店。
func workBaseline(t *testing.T, move bool) *orgFixture {
	t.Helper()
	x := orgScenario(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), x.db.Client
	base := x.source["baseline"].([]object)
	target := object{"kind": "GROUP", "key": "1", "name": "合成集团", "id": "brand"}
	if move {
		id := db.OrgUnit.Create().SetTenantID(1).SetParentID(2).SetName("合成门店").SetCode("S01").SetType("COMPANY").SaveX(ctx).ID
		target = object{"kind": "STORE", "key": fmt.Sprint(id), "name": "合成门店", "id": "brand"}
		base = append(base, object{"id": id, "kind": "STORE", "code": "S01", "brand": "a"})
	} else {
		db.OrgUnit.Delete().Where(orgunit.IDIn(2, 3)).ExecX(ctx)
		base = base[:1]
	}
	x.source["baseline"] = base
	x.publish(t, x.create("外部记录", "A03"))
	workCatalog(t, x, target, move)
	return x
}

// workCatalog 使用同一企业核准人员，不建立员工任职。
func workCatalog(t *testing.T, x *orgFixture, target object, move bool) {
	t.Helper()
	c := allocationCase{fixture: x.fixture}
	c.source = c.storeCatalog(t)
	items := c.source["items"].([]object)
	for _, act := range []string{"create", "submit", "approve", "move"} {
		objects := []object{target}
		if move && act == "create" {
			objects = []object{{"id": "dest", "kind": "COMPANY", "key": "3", "name": "品牌乙"}}
		}
		items = append(items, object{"id": "org." + act, "resource": "organization", "action": act, "name": "组织" + act, "objects": objects})
	}
	c.source["items"] = items
	c.publish(t)
	catalog(t, x.fixture, "hierarchy")
}

// workEvidence 本企业本账套的受控材料。
func workEvidence(t *testing.T, action string) {
	t.Helper()
	v := object{"tenant": 1, "book": 1, "id": 22, "business": action, "object": "brand", "title": "范围证明", "version": "r1", "text": "隔离样本"}
	path := filepath.Join(t.TempDir(), "work.json")
	raw, err := json.Marshal([]object{v})
	ensure(t, err)
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_FLOW_SOURCE_FILE", path)
}

// workPublish 规则指向已核准的第二人。
func workPublish(t *testing.T, x *orgFixture, business string) {
	t.Helper()
	r := x.call(t, workflowRoot+"rules", nil, 200)
	now := time.Now()
	nodes := []object{{"mode": "PERSON", "personKey": "m2"}}
	rule := object{"business": business, "objectId": "brand", "nodes": nodes, "from": now.Add(-time.Hour).Format(time.RFC3339), "until": now.Add(time.Hour).Format(time.RFC3339)}
	q := object{"guard": r["guard"], "requestKey": "rule-test", "rule": rule, "reason": "组织核准"}
	x.call(t, workflowRoot+"save-rule", q, 200)
}

// workThrough 从受权原单开始完整执行。
func workThrough(t *testing.T, a, b *fixture, q object) {
	t.Helper()
	q["form"].(object)["evidenceId"] = "22"
	r := a.call(t, workflowRoot+"change", q, 200)
	workConfirm(t, a, workAction(r, "SUBMIT"))
	workConfirm(t, b, workStep(workInspect(t, b, r), "APPROVE"))
	end := workConfirm(t, a, workStep(workInspect(t, a, r), "DISPATCH"))
	if end["execution"] != "APPLIED" {
		t.Fatal("组织未生效", end)
	}
}

// TestWorkflowFirstChild 只有初始根组织时按父组织授权，不默认授予新增节点。
func TestWorkflowFirstChild(t *testing.T) {
	x := workBaseline(t, false)
	workEvidence(t, "CREATE")
	_, a := workAccount(t, x, "m1", "create", "submit")
	_, b := workAccount(t, x, "m2", "approve")
	workPublish(t, x, "CREATE")
	q := workDraft(x)
	org := q["form"].(object)["organization"].(object)
	org["parentId"], org["kind"], org["name"] = 1, "BRAND", "首个品牌"
	onlyDirectoryRows(t, x.fixture, "org-units", 1)
	workThrough(t, a, b, q)
	onlyDirectoryRows(t, x.fixture, "org-units", 2)
	if sizeOf(a.call(t, workflowRoot+"desk", nil, 200)["forms"]) != 1 {
		t.Fatal("越权获得新范围")
	}
}

// TestWorkflowMove 门店改隶的接收方未授权时不得跨品牌，成功后按原编号回查。
func TestWorkflowMove(t *testing.T) {
	x := workBaseline(t, true)
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, x.create("外部记录", "A03"))
	workEvidence(t, "MOVE")
	id, a := workAccount(t, x, "m1", "move", "submit")
	_, b := workAccount(t, x, "m2", "approve")
	workPublish(t, x, "MOVE")
	checkWorkStore(t, a)
	q := workDraft(x)
	data := q["form"].(object)
	data["business"] = "MOVE"
	data["organization"] = object{"orgId": 4, "parentId": 3, "kind": "STORE", "brand": "b", "name": "合成门店", "code": "S01", "action": "MOVE", "reason": "品牌变动", "effectiveOn": x.today}
	a.call(t, workflowRoot+"change", q, 403)
	grant := directRequest(t, x.fixture, id, "GRANT")
	grant["objectId"], grant["itemId"] = "dest", "org.create"
	directCommit(t, x.fixture, grant)
	workThrough(t, a, b, q)
	if memberEntry(t, x.fixture, "org-units", float64(4))["parentId"] != float64(3) {
		t.Fatal("门店编号或父组织有误")
	}
}

// removeWork 从核准接口撤回单项权限。
func (p *workPair) removeWork(t *testing.T, id any, act string) {
	t.Helper()
	r := p.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("org."+act), hcmdirectgrant.RevokedAtIsNil()).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	q := directRequest(t, p.fixture, id, "REVOKE")
	q["recordId"], q["recordVersion"] = fmt.Sprint(r.ID), fmt.Sprint(r.Version)
	directCommit(t, p.fixture, q)
}

// TestWorkflowRevoked 审批资格失效挂起，恢复后产生新代次；执行前撤权必须受阻。
func TestWorkflowRevoked(t *testing.T) {
	p := workSetup(t)
	r := p.submit(t)
	p.removeWork(t, p.handlerID, "approve")
	if got := p.checker.call(t, workflowRoot+"desk", nil, 200); got["pending"] != "0" {
		t.Fatal("撤权仍有待办", got)
	}
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "SUSPEND"))
	workGrant(t, p.orgFixture, p.handlerID, "approve")
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "REASSIGN"))
	n := p.db.Client.HcmTask.Query().Where(hcmtask.State("OPEN"), hcmtask.Generation(2)).CountX(viewer.NewSystemViewerContext(t.Context()))
	if n != 1 {
		t.Fatal("恢复代次不唯一")
	}
	p.approve(t, r)
	p.removeWork(t, p.makerID, "submit")
	q := workStep(workInspect(t, p.checker, r), "DISPATCH")
	if end := workConfirm(t, p.checker, q); end["execution"] != "BLOCKED" {
		t.Fatal("执行前未核权", end)
	}
	onlyDirectoryRows(t, p.fixture, "org-units", 3)
}

// checkWorkStore 从已授权目录核对门店原值。
func checkWorkStore(t *testing.T, a *fixture) {
	t.Helper()
	choice := a.call(t, workflowRoot+"desk", nil, 200)["forms"].([]any)[0].(object)
	if choice["code"] != "S01" || choice["kind"] != "STORE" || choice["brand"] != "a" {
		t.Fatal("改隶应回读稳定门店资料", choice)
	}

}
