// 管理员增设和接替前必须再次核对人员证据，预约只能办理一次。
package server_test

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestManagementConflict 绑定与现有管理登记不一致时不能增设。
func TestManagementConflict(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	in := manage(t, c.fixture, "ADD", target.id)
	old := managerTicket(t, c.fixture, in)
	c.source["managers"] = append(c.source["managers"].([]object), object{"userId": target.id, "personKey": "admin-verified"})
	c.publish(t)
	c.call(t, planAdmin, in, 409)
	c.call(t, saveAdmin, old, 409)
	target.session.call(t, mgmt, nil, 403)
}

// TestManagementLostProof 人员失去核准后不得接替，依然可以撤权。
func TestManagementLostProof(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	c.call(t, saveAdmin, managerTicket(t, c.fixture, manage(t, c.fixture, "ADD", target.id)), 200)
	hand := manage(t, c.fixture, "HANDOVER", target.id)
	old := managerTicket(t, c.fixture, hand)
	path := os.Getenv("PLAT_VERIFIED_PEOPLE_FILE")
	raw, err := os.ReadFile(path)
	ensure(t, err)
	ensure(t, os.WriteFile(path, []byte(strings.ReplaceAll(string(raw), `"m1"`, `"retired"`)), 0600))
	c.call(t, planAdmin, hand, 409)
	c.call(t, saveAdmin, old, 409)
	c.call(t, saveAdmin, managerTicket(t, c.fixture, manage(t, c.fixture, "REMOVE", target.id)), 200)
	target.session.call(t, mgmt, nil, 403)
}

// TestManagementDuplicateSchedule 换请求号不能覆盖原有交接安排。
func TestManagementDuplicateSchedule(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	c.call(t, saveAdmin, managerTicket(t, c.fixture, manage(t, c.fixture, "ADD", target.id)), 200)
	hand := manage(t, c.fixture, "HANDOVER", target.id)
	hand["from"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	cmd := managerTicket(t, c.fixture, hand)
	c.call(t, saveAdmin, cmd, 200)
	before := c.counts(t)
	c.call(t, saveAdmin, cmd, 200)
	next := manage(t, c.fixture, "HANDOVER", target.id)
	next["from"] = hand["from"]
	c.call(t, planAdmin, next, 409)
	if c.counts(t) != before {
		t.Fatal("重复受理交接")
	}
}
