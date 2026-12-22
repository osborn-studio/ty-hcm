// 通过前端同一接口模拟目录更新、身份边界及独立授权来源。
package server_test

import (
	"fmt"
	"testing"
	"time"
)

// TestAllocationSourceHTTP 预览前后目录版本变化都要拒绝原请求。改键不改版本也不能复用预览。
func TestAllocationSourceHTTP(t *testing.T) {
	c := newAllocationCase(t)
	in := c.input(t, 0, choice("view", "a"))
	before := c.counts(t)
	cmd := c.review(t, in)
	c.source["version"] = "v2"
	c.publish(t)
	c.call(t, allocationPreview, in, 409)
	c.call(t, allocationChange, cmd, 409)
	// 同一业务编号不代表同一已核准条件。重用版本号时须复核实际内容。
	second := c.review(t, c.input(t, 0, choice("view", "a")))
	c.source["items"].([]object)[0]["objects"].([]object)[0]["key"] = "S3"
	c.publish(t)
	c.call(t, allocationChange, second, 409)
	if c.counts(t) != before {
		t.Fatal("核准来源变化后仍有写入")
	}
}

// TestAllocationEligibilityHTTP 平台管理角色不可从业务配置入口转授，未关联账号不能直接配置范围。
func TestAllocationEligibilityHTTP(t *testing.T) {
	c := newAllocationCase(t)
	rows := c.call(t, "hcm/roles?page=1&pageSize=20", nil, 200)["items"].([]any)
	id := roleByName(t, rows, "系统管理员")["id"]
	c.call(t, fmt.Sprintf("%s?roleId=%.0f", allocationPath, id), nil, 404)
	account, _ := onboard(t, c.fixture)
	c.call(t, c.path(uint32(account["id"].(float64))), nil, 403)
	// 同一核准文件里的其他企业或账套不能用于当前企业。
	c.source["bookId"] = "9223372036854775806"
	c.publish(t)
	c.call(t, c.path(0), nil, 403)
}

// roleByName 测试中只用已控制的企业内唯一角色名找回标识和真实版本。
func roleByName(t *testing.T, rows []any, name string) object {
	t.Helper()
	for _, entry := range rows {
		r := entry.(object)
		if r["name"] == name {
			return r
		}
	}
	t.Fatalf("找不到测试角色 %s", name)
	return nil
}

// TestAllocationRoleHistoryHTTP 停用后本人失去范围，旧预览失效。复启也不能复活撤销的分配。
func TestAllocationRoleHistoryHTTP(t *testing.T) {
	c := newAllocationCase(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a", "b"))
	c.save(t, a.id, choice("view", "a"))
	cmd := c.review(t, c.input(t, a.id, choice("view", "b")))
	rows := c.call(t, "hcm/roles?page=1&pageSize=20", nil, 200)["items"].([]any)
	r := roleByName(t, rows, "门店店长")
	stopped := c.roleChange(t, object{"action": "DISABLE", "id": c.roleID, "expectedVersion": r["version"]})
	a.expect(t, c.roleID)
	c.call(t, allocationChange, cmd, 409)
	// 重新启用没有新的成员分配。
	c.roleChange(t, object{"action": "ENABLE", "id": c.roleID, "expectedVersion": stopped["version"]})
	a.expect(t, c.roleID)
	if c.call(t, c.path(a.id), nil, 200)["assigned"] != false {
		t.Fatal("复启使旧分配恢复")
	}
}

// TestAllocationOtherRoleHTTP 只撤销一份分配时，另一份完整授权继续有效。
func TestAllocationOtherRoleHTTP(t *testing.T) {
	c := newAllocationCase(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	c.save(t, a.id, choice("view", "a"))
	second := *c
	second.roleID = c.createRole(t, "门店排班复核员")
	second.save(t, 0, choice("review", "b"))
	second.save(t, a.id, choice("review", "b"))
	if a.session.call(t, allocationMine, nil, 200)["total"] != "2" {
		t.Fatal("同一成员不能分别取得两份独立授权")
	}
	c.save(t, a.id)
	a.expect(t, second.roleID, "review/b")
}

// TestAllocationDatesHTTP 业务日期与授权有效时段分别判定，历史范围不授予当日数据。
func TestAllocationDatesHTTP(t *testing.T) {
	c := newAllocationCase(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	selectStore := choice("view", "a")
	yesterday := time.Now().UTC().Add(-48 * time.Hour).Format(time.DateOnly)
	selectStore["dateFrom"], selectStore["dateTo"] = yesterday, yesterday
	c.save(t, a.id, selectStore)
	a.expect(t, c.roleID)
	// 上限以外的时段和倒置日期均不能生效。
	in := c.input(t, a.id, choice("view", "a"))
	in["until"] = time.Now().UTC().Add(72 * time.Hour).Format(time.RFC3339)
	c.call(t, allocationPreview, in, 400)
	selectStore["dateFrom"] = time.Now().UTC().Format(time.DateOnly)
	c.call(t, allocationPreview, c.input(t, a.id, selectStore), 400)
}
