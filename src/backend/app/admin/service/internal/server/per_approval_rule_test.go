// 人事规则与组织入口分离。发布权限不赋予经办人或审批人。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// approvalPath 对外只通过选账管理服务访问。
const approvalPath = "enterprise-personnel/approvals/"

// approvalRule 仅用门店和核准来源确定公司，不信任客户端提供的公司或账号。
func approvalRule(t *testing.T, m *matchEnv, target object) object {
	t.Helper()
	list := m.call(t, approvalPath+"rules", object{}, 200)
	now := time.Now()
	r := object{"business": "PER", "objectId": "a", "from": now.Add(-time.Hour).Format(time.RFC3339), "until": now.Add(time.Hour).Format(time.RFC3339), "nodes": []object{target}}
	change := object{"guard": list["guard"], "requestKey": rand.Text(), "reason": "人工入职审批", "rule": r}
	return object{"source": matchRequest(), "change": change}
}

// TestPERApprovalPublish 发布、重放、同号异义和同范围重叠。
func TestPERApprovalPublish(t *testing.T) {
	m := draftEnv(t)
	target := object{"mode": "MANAGER"}
	q := approvalRule(t, m, target)
	path := approvalPath + "publish"
	out := m.call(t, path, q, 200)
	if out["id"] == nil || m.call(t, path, q, 200)["id"] != out["id"] {
		t.Fatal("发布重放重复写入")
	}
	q["change"].(object)["reason"] = "同号异义"
	m.call(t, path, q, 409)
	m.call(t, path, approvalRule(t, m, target), 409)
	// 组织入口应当不包含这份规则。
	m.reader.call(t, path, q, 403)
	row := m.db.Client.HcmFlowRule.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if row.FormKey != "entry" || row.BusinessCode != "PER" || row.CompanyKey != "co1" {
		t.Fatal("规则归属错误")
	}
}

// TestPERApprovalBoundaries 规则入口禁止错范围、混入组织动作或伪造身份。
func TestPERApprovalBoundaries(t *testing.T) {
	m := draftEnv(t)
	q := approvalRule(t, m, object{"mode": "MANAGER"})
	r := q["change"].(object)["rule"].(object)
	r["business"] = "CREATE"
	m.call(t, approvalPath+"publish", q, 400)
	r["business"], r["objectId"] = "PER", "b"
	m.call(t, approvalPath+"publish", q, 400)
	r["objectId"], r["company"] = "a", "co1"
	m.call(t, approvalPath+"publish", q, 400)
	if m.db.Client.HcmFlowRule.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("非法规则落库")
	}
}
