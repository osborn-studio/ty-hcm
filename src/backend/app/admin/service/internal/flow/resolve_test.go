// 独立审批人与委托约束测试。
package flow

import (
	"testing"
	"time"
)

// distinct 生成受控且独立的测试身份。
func distinct(id uint32, person string) Actor {
	return Actor{MemberID: id, BindingID: int64(id) + 10, PersonKey: person}
}

// direct 代表已经按节点筛选并完成授权核对的一条候选。
func direct(a Actor) Candidate {
	return Candidate{Principal: a, Assignee: a, PrincipalAllowed: true, AssigneeAllowed: true}
}

// route 为两个门店中第一店的岗位调整准备审批输入。
func route(a Actor) Resolution {
	return Resolution{
		TenantID: 1, BookID: 12, ScopeKey: "one", BusinessCode: "move", NodeCode: "review",
		OwnerKey: "creator", SubmitterKey: "creator", At: at, Candidates: []Candidate{direct(a)},
	}
}

// via 准备一条已批准且可验证的委托。
func via(owner, agent Actor) Candidate {
	d := &Delegation{TenantID: 1, BookID: 12, BusinessCode: "move", NodeCode: "review", Scope: []string{"one"},
		Principal: owner, Delegate: agent, Start: at, End: at.Add(time.Hour), Approved: true}
	return Candidate{Principal: owner, Assignee: agent, PrincipalAllowed: true, AssigneeAllowed: true, Delegation: d}
}

// C08 经办及提交时的任一自然人不能以其他账号或代理身份批准。
func TestFlowIdentityExclusion(t *testing.T) {
	owner, other := distinct(1, "creator"), distinct(2, "approver")
	r := route(distinct(3, "creator"))
	// 分别验证本人及双向委托。
	for _, c := range []Candidate{r.Candidates[0], via(owner, other), via(other, owner), via(other, other)} {
		// 每种冲突都不能产生合法的独立审批人。
		r.Candidates = []Candidate{c}
		_, err := Resolve(r)
		requireError(t, err, ErrForbidden)
	}
	// 自审候选不能排除其他合法处理人。
	r.Candidates = []Candidate{direct(owner), direct(other)}
	got, err := Resolve(r)
	requireError(t, err, nil)
	// 合法候选仍可独立办理。
	if got != other {
		t.Fatal("合法审批人未被选中")
	}
}

// C17 主管缺失或多个候选时明确受阻。
func TestFlowMissingOrAmbiguous(t *testing.T) {
	r := route(distinct(1, "one"))
	r.Candidates = append(r.Candidates, direct(distinct(2, "two")))
	_, err := Resolve(r)
	requireError(t, err, ErrAmbiguous)
	// 从候选集合中撤掉全部授权。
	r.Candidates = nil
	_, err = Resolve(r)
	requireError(t, err, ErrNoApprover)
}

// C18 受托人只可办理已核的本店事项，按服务端时钟判断。
func TestFlowDelegation(t *testing.T) {
	a, b := distinct(1, "origin"), distinct(2, "agent")
	r := route(a)
	r.Candidates = []Candidate{via(a, b)}
	got, err := Resolve(r)
	requireError(t, err, nil)
	// 核实真实办理人为代理人。
	if got != b {
		t.Fatal("未解析受托人")
	}
	// 同一人调店或恰好到有效期终点时不得继续办理。
	r.ScopeKey = "two"
	_, err = Resolve(r)
	requireError(t, err, ErrForbidden)
	r.ScopeKey = "one"
	r.At = at.Add(time.Hour)
	_, err = Resolve(r)
	requireError(t, err, ErrForbidden)
}

// C18 当前对象的双方完整授权、身份和委托条件须同时满足。
func TestFlowDelegationInvalidated(t *testing.T) {
	// 逐项撤销授权、委托或绑定。
	for _, mutate := range []func(*Candidate){
		func(c *Candidate) { c.PrincipalAllowed = false }, func(c *Candidate) { c.AssigneeAllowed = false },
		func(c *Candidate) { c.Assignee.BindingID++ }, func(c *Candidate) { c.Principal.BindingID++ },
		func(c *Candidate) { c.Delegation.NodeCode = "other" }, func(c *Candidate) { c.Delegation.Approved = false },
		func(c *Candidate) { c.Delegation.BookID++ }, func(c *Candidate) { c.Delegation.TenantID++ },
	} {
		// 每个变更只改变一项受信条件。
		a := distinct(1, "origin")
		r := route(a)
		r.Candidates = []Candidate{via(a, distinct(2, "agent"))}
		mutate(&r.Candidates[0])
		_, err := Resolve(r)
		requireError(t, err, ErrForbidden)
	}
}
