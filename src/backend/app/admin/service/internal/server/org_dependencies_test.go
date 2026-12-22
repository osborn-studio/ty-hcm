// 长期任职、未来岗位和成本在终止日之前必须完成清理。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestOrgHistoryDependencies 长期引用和预约引用阻止停用，恰在生效日截止的引用不再阻止。
func TestOrgHistoryDependencies(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	c := x.create("测试门店", "A01")
	c["action"], c["orgId"], c["effectiveOn"] = "DISABLE", id, x.tomorrow
	for _, name := range []string{"assignments", "references", "costs", "postings"} {
		ref := object{"tenantId": 1, "orgId": id, "period": object{"from": x.today}}
		facts := uxCheckedFacts()
		facts[name] = []object{ref}
		x.source["facts"] = facts
		x.publish(t, c)
		x.call(t, orgPreview, x.application(t), 409)
		ref["period"] = object{"from": x.tomorrow, "until": "2099-01-01"}
		x.publish(t, c)
		x.call(t, orgPreview, x.application(t), 409)
		ref["period"] = object{"from": x.today, "until": x.tomorrow}
		x.publish(t, c)
		x.call(t, orgPreview, x.application(t), 200)
	}
}

// TestOrgHistoryPendingJob 预约停用不能被后续新增的长期岗位卡住。
func TestOrgHistoryPendingJob(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	c := x.create("测试门店", "A01")
	c["action"], c["orgId"], c["effectiveOn"] = "DISABLE", id, x.tomorrow
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, c)
	req := x.application(t)
	x.call(t, orgPreview, req, 200)
	x.call(t, orgApply, req, 200)
	x.call(t, "positions", orgPosition(id), 409)
	x.call(t, "positions", orgPosition(2), 200)
	onlyDirectoryRows(t, x.fixture, "positions", 1)
}

// TestOrgHistoryLateDependency 核准后、投影前出现新的长期引用，不能投影成停用。
func TestOrgHistoryLateDependency(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := x.db.Client
	v := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(int64(id.(float64)))).OnlyX(ctx)
	db.HcmOrgVersion.UpdateOneID(v.ID).SetStatus("OFF").ClearAppliedAt().ExecX(ctx)
	facts := uxCheckedFacts()
	facts["references"] = []object{{"tenantId": 1, "orgId": id, "period": object{"from": x.today}}}
	x.source["facts"] = facts
	x.publish(t, x.create("额外门店", "other"))
	x.call(t, "org-units?all=true", nil, 409)
	if db.HcmOrgVersion.GetX(ctx, v.ID).AppliedAt != nil {
		t.Fatal("错误投影")
	}
	delete(x.source, "facts")
	x.publish(t, x.create("额外门店", "other"))
	x.call(t, "org-units?all=true", nil, 409)
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, x.create("额外门店", "other"))
	if memberEntry(t, x.fixture, "org-units", id)["status"] != "OFF" {
		t.Fatal("引用解除后未恢复投影")
	}
}
