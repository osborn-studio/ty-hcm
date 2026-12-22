// 隔离库下的实际登录、增设、撤销与交接。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"
)

const (
	mgmt      = "hcm/administrators"
	planAdmin = mgmt + "/preview"
	saveAdmin = mgmt + "/change"
)

// managerState 不以显示名决定权限。
func managerState(t *testing.T, f *fixture, id uint32) object {
	t.Helper()
	return f.call(t, fmt.Sprintf("%s?userId=%d", mgmt, id), nil, 200)
}

// manage 使用刚读到的配置版本和本账套真实上限。
func manage(t *testing.T, f *fixture, action string, id uint32) object {
	t.Helper()
	v := managerState(t, f, id)
	in := object{"userId": id, "action": action, "reason": "管理交接", "requestKey": rand.Text(), "guardVersion": v["guardVersion"]}
	if action == "ADD" {
		in["until"] = v["ceilingUntil"]
	}
	return in
}

// managerTicket 不能在确认时更换申请。
func managerTicket(t *testing.T, f *fixture, in object) object {
	t.Helper()
	v := f.call(t, planAdmin, in, 200)
	if v["bookName"] == "" || v["gapBefore"] == "" || v["guardVersion"] != in["guardVersion"] || v["ticket"] == "" {
		t.Fatal("缺少账套、缺口或票据")
	}
	return object{"action": in["action"], "userId": in["userId"], "requestKey": in["requestKey"], "ticket": v["ticket"]}
}

// TestManagementHandover 增设成功后才允许交接，原授权不能继续使用。
func TestManagementHandover(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	target.session.call(t, mgmt, nil, 403)
	before := c.counts(t)
	add := managerTicket(t, c.fixture, manage(t, c.fixture, "ADD", target.id))
	if c.counts(t) != before {
		t.Fatal("预览新增了永久记录")
	}
	c.call(t, saveAdmin, add, 200)
	c.call(t, saveAdmin, add, 200)
	c.once(t, before)
	managerState(t, target.session, 0)
	cmd := managerTicket(t, c.fixture, manage(t, c.fixture, "HANDOVER", target.id))
	if c.call(t, saveAdmin, cmd, 200)["released"] != true {
		t.Fatal("交出者未被明确告知已失权")
	}
	c.call(t, mgmt, nil, 403)
	managerState(t, target.session, 0)
	target.expect(t, c.roleID)
}

// TestManagementGap 未来生效或提前到期的管理人均不能填补空档。
func TestManagementGap(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	in := manage(t, c.fixture, "ADD", target.id)
	in["from"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	in["until"] = time.Now().UTC().Add(4 * time.Hour).Format(time.RFC3339)
	c.call(t, saveAdmin, managerTicket(t, c.fixture, in), 200)
	target.session.call(t, mgmt, nil, 403)
	hand := manage(t, c.fixture, "HANDOVER", target.id)
	c.call(t, planAdmin, hand, 409)
	hand["from"] = time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	c.call(t, planAdmin, hand, 409)
	revoke := managerTicket(t, c.fixture, manage(t, c.fixture, "REMOVE", target.id))
	c.call(t, saveAdmin, revoke, 200)
	if len(managerState(t, c.fixture, target.id)["windows"].([]any)) != 0 {
		t.Fatal("预约仍存在")
	}
}

// TestManagementSelfAndStale 禁止关联人增权、禁止覆盖新版本。
func TestManagementSelfAndStale(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	in := manage(t, c.fixture, "ADD", target.id)
	cmd := managerTicket(t, c.fixture, in)
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	c.call(t, planAdmin, in, 403)
	c.call(t, saveAdmin, cmd, 403)
	c.source["managers"].([]object)[0]["personKey"] = "admin-verified"
	c.publish(t)
	c.save(t, 0, choice("view", "a"))
	c.call(t, saveAdmin, cmd, 409)
	target.session.call(t, mgmt, nil, 403)
}

// TestManagementSchedule 预约交接必须当刻无缝衔接。
func TestManagementSchedule(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	start := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	in := manage(t, c.fixture, "ADD", target.id)
	in["from"] = start
	c.call(t, saveAdmin, managerTicket(t, c.fixture, in), 200)
	hand := manage(t, c.fixture, "HANDOVER", target.id)
	c.call(t, planAdmin, hand, 409)
	hand["from"] = start
	c.call(t, saveAdmin, managerTicket(t, c.fixture, hand), 200)
	if managerState(t, c.fixture, 0)["actorUntil"] != start {
		t.Fatal("截止时刻与交接时刻不同")
	}
	target.session.call(t, mgmt, nil, 403)
}
