// 验证不同成员、门店和角色间不能拼接权限。
package policy

import (
	"testing"
	"time"
)

// 仅用合成组织标识建立完整授权。
func allowed(now time.Time) Grant {
	// 同一个分配同时覆盖菜单、功能、数据和流程。
	return Grant{Tenant: 1, Book: 1, Member: 7, Action: "review", Menu: "pay", Enabled: true,
		Fields: map[string][]string{"wage": {"read"}}, Node: "manager", Flow: "approve",
		State: []string{"pending"}, From: now, Until: now.Add(time.Hour),
		Ceiling: []string{"A", "B"}, Objects: []string{"A"}, Groups: []string{"G"},
		First: "2026-04-01", Last: "2026-04-30"}
}

// 真实请求在仓储中按业务事实生成所需对象。
func sample(now time.Time) Request {
	return Request{Tenant: 1, Book: 1, Member: 7, At: now, Action: "review", Menu: "pay", Flow: "approve",
		Node: "manager", State: "pending", Fields: map[string]string{"wage": "read"},
		Objects: []string{"A"}, Group: "G", Date: "2026-04-30", Actor: "reviewer", Maker: "maker"}
}

// TestCapabilityScope 查询只显示无待核件时的单对象能力，不能取得实际复核决定。
func TestCapabilityScope(t *testing.T) {
	now := time.Now().UTC()
	q, g := sample(now), allowed(now)
	if g.CoversCapability(q) {
		t.Fatal("不得用目录分支决定已有经办人的业务请求")
	}
	q.Maker = ""
	if !g.CoversCapability(q) || Allows(q, []Grant{g}) {
		t.Fatal("展示资格与业务核准未隔离")
	}
	// 拒绝行与多对象请求都不能借单行展示扩大能力。
	g.Deny = true
	if g.CoversCapability(q) {
		t.Fatal("拒绝行被用作能力")
	}
	g.Deny, g.Objects, q.Objects = false, g.Ceiling, g.Ceiling
	if g.CoversCapability(q) {
		t.Fatal("单行提示错误覆盖多个对象")
	}
}

// 每项校验前都先验证基准允许，避免全部拒绝也能通过。
func TestAccessBoundary(t *testing.T) {
	now := time.Now().UTC()
	r := sample(now)
	a := allowed(now)
	check(t, r, []Grant{a}, true)
	// 其他角色即使有该对象，没有菜单也不能补齐。
	b := a
	b.Enabled = false
	b.Objects = []string{"B"}
	r.Objects = []string{"B"}
	check(t, r, []Grant{a, b}, false)
	// 读取整个文件必须同一份授权覆盖所有对象。
	b.Enabled = true
	r.Objects = []string{"A", "B"}
	check(t, r, []Grant{a, b}, false)
}

// 数据范围受限时，拒绝项优先于其他完整授权。
func TestGrantDeny(t *testing.T) {
	now := time.Now().UTC()
	r := sample(now)
	a := allowed(now)
	b := a
	b.Deny = true
	b.Objects = nil
	b.Enabled = false
	check(t, r, []Grant{a, b}, false)
	b.Ceiling = []string{"B"}
	check(t, r, []Grant{a, b}, true)
}

// 针对单项约束改变请求，确认其他条件不能补权。
func TestScopeAndField(t *testing.T) {
	now := time.Now().UTC()
	a := allowed(now)
	for _, alter := range changes() {
		// 每次重新构造，防止引用字段污染。
		r := sample(now)
		alter(&r)
		check(t, r, []Grant{a}, false)
	}
}

// 请求的任一维度失配均应拒绝。
func changes() []func(*Request) {
	return []func(*Request){
		func(r *Request) { r.Tenant++ }, func(r *Request) { r.Book++ },
		func(r *Request) { r.Member++ }, func(r *Request) { r.Group = "other" },
		func(r *Request) { r.At = r.At.Add(time.Hour) }, func(r *Request) { r.Action = "export" },
		func(r *Request) { r.Date = "2026-05-01" }, func(r *Request) { r.Actor = r.Maker },
		func(r *Request) { r.Fields["wage"] = "export" }, func(r *Request) { r.State = "done" },
		func(r *Request) { r.Node = "other" }, func(r *Request) { r.Flow = "return" },
		func(r *Request) { r.Objects = nil }, func(r *Request) { r.Menu = "" },
	}
}

// 调用公开判定函数，不观察内部实现。
func check(t *testing.T, r Request, grants []Grant, want bool) {
	t.Helper()
	if got := Allows(r, grants); got != want {
		t.Errorf("期望 %v，实际 %v，请求 %+v", want, got, r)
	}
}
