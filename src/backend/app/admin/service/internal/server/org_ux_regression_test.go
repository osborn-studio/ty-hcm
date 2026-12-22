// 关闭简化办理与重建服务后，在保留的原查询和授权接口核对已生效结果。
package server_test

import (
	"fmt"
	"testing"
)

// TestOrgUXRegressionPolicy 冻结新的直接保存，删除政策不能消除已生效原单或放行旧预览。
func TestOrgUXRegressionPolicy(t *testing.T) {
	x := orgScenario(t)
	x.open(t)
	uxCertified(x)
	x.publish(t, x.create("测试门店", "A01"))
	q := uxPatch(t, x, "name", "已核品牌")
	x.call(t, uxPreview, q, 200)
	id := x.call(t, uxApply, q, 200)["id"]
	q2 := uxIntent(t, x)
	if x.call(t, uxPreview, q2, 200)["route"] != "DIRECT" {
		t.Fatal("未得到待确认预览")
	}
	delete(x.source, "policies")
	x.publish(t, x.create("测试门店", "A01"))
	x.call(t, uxApply, q2, 409)
	uxRebuild(x.fixture)
	x.token = x.call(t, "login", x.login, 200)["access_token"].(string)
	if x.find(t, id, x.today)["node"].(object)["name"] != "已核品牌" || x.call(t, uxPreview, q2, 200)["route"] != "APPROVAL" {
		t.Fatal("冻结或原查询失效")
	}
}

// TestOrgUXRegressionGrant 两位成员中一位已撤权，重启后从原用户页与本人会话验证。
func TestOrgUXRegressionGrant(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "recheck")
	role := enterpriseMemberRole(t, f)
	a, one := uxHire(t, f, "m1")
	b, two := uxHire(t, f, "m2")
	uxAssign(t, f, a, editorAllocation(role, "a"))
	uxAssign(t, f, b, editorAllocation(role, "b"))
	uxAssign(t, f, a, object{"action": "REVOKE", "roleId": role, "sourceVersion": "v1"})
	uxRebuild(f)
	f.call(t, editorPath, nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	v := f.call(t, fmt.Sprint(editorPath, "?userId=", a), nil, 200)
	if sizeOf(v["assignments"]) != 0 || sizeOf(v["previousAssignments"]) == 0 {
		t.Fatal("撤销回读异常")
	}
	directLogin(t, f, one).call(t, allocationMine, nil, 403)
	other := storeMember{uint32(b.(float64)), directLogin(t, f, two)}
	other.expect(t, role, "view/b")
}
