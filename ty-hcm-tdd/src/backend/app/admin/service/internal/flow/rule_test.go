// 固定审批规则边界验证。
package flow

import (
	"errors"
	"testing"
	"time"
)

// 固定审批时间，避免用机时造成不确定结果。
var at = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

// 生成相互独立的已展开组织范围。
func sampleRule() Rule {
	// 每次生成新节点，不共享可变切片。
	return Rule{
		TenantID: 1, BookID: 12, CompanyKey: "co", BusinessCode: "move", FormKey: "form",
		Scope: []string{"one", "two"}, Start: at, End: at.Add(time.Hour),
		Nodes: []Node{{Code: "review", Mode: "ROLE", RoleID: 5, Action: "review"}, {Code: "confirm", Mode: "MANAGER", Action: "confirm"}},
	}
}

// 统一核对业务拒绝类别。
func requireError(t *testing.T, got, want error) {
	t.Helper()
	// 必须匹配具体的拒绝原因。
	if !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// C25 按同一组织版本展开后判定时间与门店交集。
func TestFlowRuleOverlap(t *testing.T) {
	old := []Rule{sampleRule()}
	current := sampleRule()
	current.Scope = []string{"two"}
	requireError(t, CheckRule(current, old), ErrConflict)
	// 时间相接、企业隔离、无交集门店均可发布。
	current.Start, current.End = old[0].End, old[0].End.Add(time.Hour)
	requireError(t, CheckRule(current, old), nil)
	current = sampleRule()
	current.TenantID++
	requireError(t, CheckRule(current, old), nil)
	current = sampleRule()
	current.Scope = []string{"three"}
	requireError(t, CheckRule(current, old), nil)
}

// 拒绝空目标、重复节点、空范围及倒置区间。
func TestFlowRuleInvalid(t *testing.T) {
	// 以单一不合法条件分别测试。
	for _, mutate := range []func(*Rule){
		func(r *Rule) { r.Scope = nil },
		func(r *Rule) { r.End = r.Start },
		func(r *Rule) { r.Nodes[1].Code = r.Nodes[0].Code },
		func(r *Rule) { r.Nodes[0].RoleID = 0 },
		func(r *Rule) { r.Nodes[0].Mode = "PERSON" },
		func(r *Rule) { r.Nodes = nil },
	} {
		// 规则未通过校验不允许进入后续流程。
		r := sampleRule()
		mutate(&r)
		requireError(t, CheckRule(r, nil), ErrInvalid)
	}
}
