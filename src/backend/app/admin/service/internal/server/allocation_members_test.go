// 真实账号绑定后，以两个不同的登录会话逐项核实当前可用范围。
package server_test

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// storeMember 同时保留管理端使用的目标账号编号和独立成员会话。
type storeMember struct {
	id      uint32   // 账号标识
	session *fixture // 本人持有的登录会话
}

// hire 依次开户、关联一名同名员工，然后使用该成员自己的凭据登录。
func (c *allocationCase) hire(t *testing.T, key string) storeMember {
	t.Helper()
	in := newAccountInput(t, c.fixture)
	in["username"] = "store-member-" + key
	row := c.call(t, changePath, confirmInput(t, c.fixture, in), 200)
	bind := actionInput(row, "BIND")
	bind["personKey"] = key
	c.call(t, changePath, confirmInput(t, c.fixture, bind), 200)
	// 绑定后再签发本人令牌，后续所有变更都应在该会话的回读中体现。
	member := *c.fixture
	member.token = ""
	auth := object{"username": in["username"], "password": in["password"], "grant_type": "password"}
	member.token = member.call(t, "login", auth, 200)["access_token"].(string)
	return storeMember{uint32(row["id"].(float64)), &member}
}

// expect 只按当前登录人的真实数据校验总数和每个角色、事项与具体对象组合。
func (m storeMember) expect(t *testing.T, role uint32, pairs ...string) {
	t.Helper()
	mine := m.session.call(t, allocationMine, nil, 200)
	if mine["total"] != fmt.Sprint(len(pairs)) {
		t.Fatalf("本人范围总数错误 期望 %d 实际 %v", len(pairs), mine["total"])
	}
	var got []string
	// 不能拿同名角色或另一成员的对象填充数量。
	for _, entry := range mine["items"].([]any) {
		row := entry.(object)
		if row["roleId"] != fmt.Sprint(role) {
			t.Fatalf("本人收到其他角色数据 %v", row["roleId"])
		}
		got = append(got, fmt.Sprint(row["itemId"], "/", row["objectId"]))
	}
	slices.Sort(got)
	if !slices.Equal(got, pairs) {
		t.Fatalf("本人期望 %v 实际 %v", pairs, got)
	}
}

// TestAllocationStoresHTTP C29 同一角色，两人可操作范围互相独立。
func TestAllocationStoresHTTP(t *testing.T) {
	c := newAllocationCase(t)
	a, b := c.hire(t, "m1"), c.hire(t, "m2")
	c.save(t, 0, choice("view", "a", "b"))
	c.save(t, 0, choice("review", "a"))
	c.save(t, a.id, choice("view", "a"), choice("review", "a"))
	c.save(t, b.id, choice("view", "b"))
	a.expect(t, c.roleID, "review/a", "view/a")
	b.expect(t, c.roleID, "view/b")
	// 调整甲店长只影响本人，同角色下乙的授权不跟随。
	c.save(t, a.id, choice("view", "b"))
	a.expect(t, c.roleID, "view/b")
	b.expect(t, c.roleID, "view/b")
	assertSelection(t, c.call(t, c.path(a.id), nil, 200), "view", "b")
	// 乙撤销后仍保留甲的完整授权。
	c.save(t, b.id)
	b.expect(t, c.roleID)
	a.expect(t, c.roleID, "view/b")
	assertSelection(t, c.call(t, c.path(0), nil, 200), "view", "a", "b")
}

// TestAllocationIntersectionHTTP C36 收窄上限只保留交集，放宽不会自动给任何人补回已撤销范围。
func TestAllocationIntersectionHTTP(t *testing.T) {
	c := newAllocationCase(t)
	a, b := c.hire(t, "m1"), c.hire(t, "m2")
	c.save(t, 0, choice("view", "a", "b"))
	c.save(t, a.id, choice("view", "a", "b"))
	c.save(t, b.id, choice("view", "b"))
	c.save(t, 0, choice("view", "a"))
	a.expect(t, c.roleID, "view/a")
	b.expect(t, c.roleID)
	// 上限之外的新选择也不得落库。
	c.call(t, allocationPreview, c.input(t, b.id, choice("view", "b")), 400)
	c.save(t, 0, choice("view", "a", "b"))
	a.expect(t, c.roleID, "view/a")
	b.expect(t, c.roleID)
	assertSelection(t, c.call(t, c.path(a.id), nil, 200), "view", "a")
	assertSelection(t, c.call(t, c.path(b.id), nil, 200), "view")
}

// TestAllocationIndependentActionsHTTP 同一对象仅撤下复核，查看仍生效，随后显式清空全部选择。
func TestAllocationIndependentActionsHTTP(t *testing.T) {
	c := newAllocationCase(t)
	member := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	c.save(t, 0, choice("review", "a"))
	c.save(t, member.id, choice("view", "a"), choice("review", "a"))
	member.expect(t, c.roleID, "review/a", "view/a")
	// 同一店铺不共享查看和复核两种授权。
	c.save(t, member.id, choice("view", "a"))
	member.expect(t, c.roleID, "view/a")
	row := c.call(t, c.path(member.id), nil, 200)
	assertSelection(t, row, "view", "a")
	assertSelection(t, row, "review")
	// 清空顶层列表后保留角色分配，无数据范围。
	in := c.input(t, member.id, choice("view", "a"))
	in["choices"] = []object{}
	c.call(t, allocationChange, c.review(t, in), 200)
	member.expect(t, c.roleID)
	if c.call(t, c.path(member.id), nil, 200)["assigned"] != true {
		t.Fatal("清空选择误撤角色分配")
	}
}

// TestAllocationEmptyFutureHTTP 空集合或未来分配只产生可回读的成员关系，当前不享有数据。
func TestAllocationEmptyFutureHTTP(t *testing.T) {
	c := newAllocationCase(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	c.save(t, a.id, choice("view"))
	if c.call(t, c.path(a.id), nil, 200)["assigned"] != true {
		t.Fatal("空范围的成员角色关系未落库")
	}
	a.expect(t, c.roleID)
	// 预约授权在生效前可撤销，不能提前使用。
	in := c.input(t, a.id, choice("view", "a"))
	in["from"] = time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	c.call(t, allocationChange, c.review(t, in), 200)
	assertSelection(t, c.call(t, c.path(a.id), nil, 200), "view", "a")
	a.expect(t, c.roleID)
	c.save(t, a.id)
	if c.call(t, c.path(a.id), nil, 200)["assigned"] != false {
		t.Fatal("预约授权未被撤下")
	}
	a.expect(t, c.roleID)
}
