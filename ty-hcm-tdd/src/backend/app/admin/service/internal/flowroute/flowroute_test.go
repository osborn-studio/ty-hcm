// 待审候选筛选的纯逻辑测试，每个用例最后都交给 flow.Resolve 判定。
package flowroute

import (
	"errors"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
)

// at 是固定的核权时刻，用例不依赖真实时钟。
var at = time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

// person 生成一位身份完整的成员，绑定号随成员编号确定。
func person(id uint32, key string) flow.Actor {
	return flow.Actor{MemberID: id, BindingID: int64(id) + 10, PersonKey: key}
}

// member 生成一位获权的成员并赋予角色。
func member(a flow.Actor, roles ...uint32) Member {
	return Member{Actor: a, RoleIDs: roles, Allowed: true}
}

// disallowed 返回同一成员失去完整授权的副本。
func disallowed(m Member) Member {
	m.Allowed = false
	return m
}

// own 描述一条本人办理的候选。
func own(m Member) flow.Candidate {
	return flow.Candidate{Principal: m.Actor, Assignee: m.Actor, PrincipalAllowed: m.Allowed, AssigneeAllowed: m.Allowed}
}

// base 生成岗位调整在 review 节点的判定请求，并故意带一条不该被沿用的旧候选。
func base() flow.Resolution {
	return flow.Resolution{
		TenantID: 1, BookID: 12, BusinessCode: "move", NodeCode: "review", ScopeKey: "one",
		OwnerKey: "creator", SubmitterKey: "creator", At: at, Candidates: []flow.Candidate{{Assignee: person(99, "stale")}},
	}
}

// input 以角色节点和给定成员组成一次筛选依据。
func input(members ...Member) Input {
	return Input{Base: base(), Node: flow.Node{Code: "review", Mode: "ROLE", RoleID: 5, Action: "review"}, Members: members}
}

// designated 把筛选依据的节点改为指定人。
func designated(key string, in Input) Input {
	in.Node = flow.Node{Code: "review", Mode: "PERSON", PersonKey: key, Action: "review"}
	return in
}

// managed 把筛选依据的节点改为主管，并给出已核实的主管键。
func managed(keys []string, in Input) Input {
	in.Node = flow.Node{Code: "review", Mode: "MANAGER", Action: "review"}
	in.Managers = keys
	return in
}

// changed 返回节点被改动一次的筛选依据副本。
func changed(in Input, edit func(*flow.Node)) Input {
	edit(&in.Node)
	return in
}

// named 是能报出用例名并独立运行为子测试的用例。
type named interface {
	name() string     // 用例名。
	run(t *testing.T) // 以子测试方式运行。
}

// runCases 把一组用例逐条作为子测试运行。
func runCases[T named](t *testing.T, cases []T) {
	t.Helper()
	// 每条用例独立成子测试，失败时可以直接定位。
	for _, c := range cases {
		t.Run(c.name(), c.run)
	}
}

// deep 复制切片并逐项深拷贝，dup 负责复制元素内部的切片或指针。
func deep[T any](list []T, dup func(T) T) []T {
	copied := slices.Clone(list)
	// 逐项替换为深拷贝后的元素。
	for i := range copied {
		copied[i] = dup(copied[i])
	}
	return copied
}

// cloneMembers 深拷贝成员，角色切片另行复制。
func cloneMembers(members []Member) []Member {
	return deep(members, func(m Member) Member {
		m.RoleIDs = slices.Clone(m.RoleIDs)
		return m
	})
}

// cloneDelegations 深拷贝委托，范围切片另行复制。
func cloneDelegations(list []flow.Delegation) []flow.Delegation {
	return deep(list, func(d flow.Delegation) flow.Delegation {
		d.Scope = slices.Clone(d.Scope)
		return d
	})
}

// cloneCandidates 深拷贝候选，委托指针指向的值另行复制。
func cloneCandidates(list []flow.Candidate) []flow.Candidate {
	return deep(list, func(c flow.Candidate) flow.Candidate {
		// 只有带委托的候选需要复制指针指向的值。
		if c.Delegation != nil {
			copied := cloneDelegations([]flow.Delegation{*c.Delegation})
			c.Delegation = &copied[0]
		}
		return c
	})
}

// snapshot 深拷贝一份筛选依据，所有切片和委托指针指向的值都另行复制。
func snapshot(in Input) Input {
	saved := in
	saved.Members, saved.Managers = cloneMembers(in.Members), slices.Clone(in.Managers)
	saved.Delegations, saved.Base.Candidates = cloneDelegations(in.Delegations), cloneCandidates(in.Base.Candidates)
	return saved
}

// sameMember 判定两位成员的身份、角色和资格是否完全相同。
func sameMember(a, b Member) bool {
	return a.Actor == b.Actor && a.Allowed == b.Allowed && slices.Equal(a.RoleIDs, b.RoleIDs)
}

// sameGrant 判定两条委托的全部字段和范围是否相同。
func sameGrant(a, b flow.Delegation) bool {
	return a.TenantID == b.TenantID && a.BookID == b.BookID && a.BusinessCode == b.BusinessCode &&
		a.NodeCode == b.NodeCode && slices.Equal(a.Scope, b.Scope) && a.Principal == b.Principal &&
		a.Delegate == b.Delegate && a.Start.Equal(b.Start) && a.End.Equal(b.End) && a.Approved == b.Approved
}

// sameDelegation 判定两个委托指针是否同为空或指向相同的委托。
func sameDelegation(a, b *flow.Delegation) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	}
	// 都非空时逐字段比较。
	return sameGrant(*a, *b)
}

// sameCandidates 判定两组候选是否逐项相同，含双方资格和委托。
func sameCandidates(got, want []flow.Candidate) bool {
	return slices.EqualFunc(got, want, func(a, b flow.Candidate) bool {
		return a.Principal == b.Principal && a.Assignee == b.Assignee && a.PrincipalAllowed == b.PrincipalAllowed &&
			a.AssigneeAllowed == b.AssigneeAllowed && sameDelegation(a.Delegation, b.Delegation)
	})
}

// carried 判定两份判定请求除候选外的字段是否逐一相同。
func carried(got, want flow.Resolution) bool {
	// 候选单独比较，这里只看其余字段。
	return got.TenantID == want.TenantID && got.BookID == want.BookID && got.BusinessCode == want.BusinessCode &&
		got.NodeCode == want.NodeCode && got.ScopeKey == want.ScopeKey && got.OwnerKey == want.OwnerKey &&
		got.SubmitterKey == want.SubmitterKey && got.At.Equal(want.At)
}

// sameInput 判定两份筛选依据是否完全相同，含节点、成员、主管、委托和判定请求。
func sameInput(got, want Input) bool {
	return got.Node == want.Node && carried(got.Base, want.Base) && sameCandidates(got.Base.Candidates, want.Base.Candidates) &&
		slices.EqualFunc(got.Members, want.Members, sameMember) && slices.Equal(got.Managers, want.Managers) &&
		slices.EqualFunc(got.Delegations, want.Delegations, sameGrant)
}

// spoil 改动筛选依据中能改的字段和切片元素，模拟调用方在筛选之后继续使用入参。
func spoil(in *Input) {
	// 判定请求的文本、时刻和旧候选。
	in.Base.ScopeKey, in.Base.At = "spoilt", at.Add(time.Hour)
	clear(in.Base.Candidates)
	// 成员及其角色。
	for i := range in.Members {
		in.Members[i].Allowed = !in.Members[i].Allowed
		clear(in.Members[i].RoleIDs)
	}
	// 主管键和委托。
	for i := range in.Managers {
		in.Managers[i] = "spoilt"
	}
	for i := range in.Delegations {
		in.Delegations[i].Approved = false
		clear(in.Delegations[i].Scope)
	}
}

// routeCase 是一次筛选及其期望：先核对候选，再交 flow.Resolve 核对最终结论。
type routeCase struct {
	label string           // 用例名。
	in    Input            // 筛选依据。
	want  []flow.Candidate // 期望的候选，按顺序逐项比较。
	err   error            // 期望 Build 返回的错误，nil 表示筛选成功。
	final error            // 期望 flow.Resolve 返回的错误，nil 表示唯一确定。
	pick  flow.Actor       // 唯一确定时期望的实际办理人。
}

// name 返回用例名。
func (c routeCase) name() string {
	return c.label
}

// resolved 构造筛选成功且最终唯一确定的用例。
func resolved(label string, pick flow.Actor, in Input, want ...flow.Candidate) routeCase {
	return routeCase{label: label, in: in, want: want, pick: pick}
}

// blocked 构造筛选成功但最终受阻的用例。
func blocked(label string, in Input, final error, want ...flow.Candidate) routeCase {
	return routeCase{label: label, in: in, want: want, final: final}
}

// rejected 构造筛选阶段即被拒绝的用例。
func rejected(label string, in Input) routeCase {
	return routeCase{label: label, in: in, err: flow.ErrInvalid}
}

// matches 判定筛选结果是否符合期望。
func (c routeCase) matches(in Input, got flow.Resolution, err error) bool {
	// 期望被拒绝：错误一致且不留下任何字段。
	if c.err != nil {
		return errors.Is(err, c.err) && carried(got, flow.Resolution{}) && len(got.Candidates) == 0
	}
	// 期望成功：无错误，候选全新且与期望一致，判定请求的其余字段保留。
	return err == nil && sameCandidates(got.Candidates, c.want) && carried(got, in.Base)
}

// run 在入参的深拷贝上筛选并判定，最后核对入参未被修改、结果不随入参变化。
func (c routeCase) run(t *testing.T) {
	t.Helper()
	// 在深拷贝上运行，稍后可以随意改写而不影响用例数据。
	in := snapshot(c.in)
	before := snapshot(in)
	got, err := Build(in)
	// 依次核对筛选结果、最终结论、入参只读和结果独立。
	if !c.matches(in, got, err) {
		t.Errorf("期望候选 %+v（错误 %v），实际候选 %+v（错误 %v）", c.want, c.err, got.Candidates, err)
	}
	c.resolve(t, got)
	c.readOnly(t, in, before)
	c.detached(t, &in, got)
}

// resolve 把筛选结果交给 flow.Resolve，核对最终结论。
func (c routeCase) resolve(t *testing.T, got flow.Resolution) {
	t.Helper()
	// 筛选已被拒绝时没有可判定的结果。
	if c.err != nil {
		return
	}
	actor, err := flow.Resolve(got)
	// 回避、歧义和权限都由 flow 统一判定。
	if !errors.Is(err, c.final) || err == nil && actor != c.pick {
		t.Errorf("flow.Resolve 期望 %v（%+v），实际 %v（%+v）", c.final, c.pick, err, actor)
	}
}

// readOnly 核对筛选没有修改入参的切片和指针。
func (c routeCase) readOnly(t *testing.T, in, before Input) {
	t.Helper()
	// 筛选前后的入参须逐项完全相同。
	if !sameInput(in, before) {
		t.Errorf("入参被修改：%+v", in)
	}
}

// detached 在调用方随意改写入参之后，核对候选和再次判定的结论都不变。
func (c routeCase) detached(t *testing.T, in *Input, got flow.Resolution) {
	t.Helper()
	// 期望被拒绝的用例没有需要保护的结果。
	if c.err != nil {
		return
	}
	// 先记下当前的候选和最终结论。
	frozen := cloneCandidates(got.Candidates)
	first, want := flow.Resolve(got)
	// 模拟调用方继续使用这些入参并四处改写。
	spoil(in)
	again, err := flow.Resolve(got)
	// 候选和最终结论都不随入参变化。
	if !sameCandidates(got.Candidates, frozen) || !errors.Is(err, want) || err == nil && again != first {
		t.Errorf("结果随入参变化：候选 %+v，判定 %v", got.Candidates, err)
	}
}

// 角色节点只取持有该角色的有效成员；多人、无人和自审的结论都交给 flow.Resolve。
func TestBuildRole(t *testing.T) {
	// creator 是经办人本人的另一个账号，持有同一角色。
	approver := member(person(2, "approver"), 5)
	helper, creator := member(person(4, "helper"), 5, 9), member(person(5, "creator"), 5)
	outsider := member(person(6, "outsider"), 9)
	runCases(t, []routeCase{
		resolved("single_role_member", approver.Actor, input(approver, outsider), own(approver)),
		blocked("two_role_members", input(approver, helper), flow.ErrAmbiguous, own(approver), own(helper)),
		resolved("only_allowed_member", helper.Actor, input(disallowed(approver), helper), own(disallowed(approver)), own(helper)),
		blocked("no_member_with_role", input(outsider), flow.ErrNoApprover),
		// 经办人换一个账号持有角色，也不能批准自己的单据。
		blocked("owner_other_account", input(creator), flow.ErrForbidden, own(creator)),
		resolved("owner_other_account_excluded", helper.Actor, input(creator, helper), own(creator), own(helper)),
	})
}

// 指定人节点按稳定人员键取人，同一自然人的多个账号不去重。
func TestBuildPerson(t *testing.T) {
	approver, helper := member(person(2, "approver"), 9), member(person(4, "helper"))
	// 同一自然人的另一个账号。
	alias := member(person(7, "approver"))
	owner := member(person(5, "creator"))
	runCases(t, []routeCase{
		resolved("designated_person", approver.Actor, designated("approver", input(approver, helper)), own(approver)),
		blocked("same_person_two_accounts", designated("approver", input(approver, alias)), flow.ErrAmbiguous, own(approver), own(alias)),
		resolved("only_allowed_account", alias.Actor, designated("approver", input(disallowed(approver), alias)), own(disallowed(approver)), own(alias)),
		blocked("designated_person_missing", designated("nobody", input(approver, helper)), flow.ErrNoApprover),
		blocked("designated_owner_account", designated("creator", input(owner)), flow.ErrForbidden, own(owner)),
	})
}

// 主管节点按已核实的主管键集合取人，主管不是成员或已失权时受阻。
func TestBuildManager(t *testing.T) {
	approver, helper := member(person(2, "approver")), member(person(4, "helper"))
	owner := member(person(5, "creator"))
	runCases(t, []routeCase{
		resolved("single_manager", approver.Actor, managed([]string{"approver"}, input(approver, helper)), own(approver)),
		blocked("two_managers", managed([]string{"approver", "helper"}, input(approver, helper)), flow.ErrAmbiguous, own(approver), own(helper)),
		blocked("no_verified_manager", managed(nil, input(approver)), flow.ErrNoApprover),
		blocked("manager_not_a_member", managed([]string{"approver"}, input(helper)), flow.ErrNoApprover),
		blocked("manager_lost_authority", managed([]string{"approver"}, input(disallowed(approver))), flow.ErrForbidden, own(disallowed(approver))),
		blocked("manager_is_owner", managed([]string{"creator"}, input(owner)), flow.ErrForbidden, own(owner)),
	})
}

// 节点编号与目标节点不一致、动作缺失、目标混用或成员编号重复时拒绝筛选。
func TestBuildRejected(t *testing.T) {
	approver := member(person(2, "approver"), 5)
	runCases(t, []routeCase{
		rejected("node_code_mismatch", changed(input(approver), func(n *flow.Node) { n.Code = "confirm" })),
		rejected("empty_action", changed(input(approver), func(n *flow.Node) { n.Action = "" })),
		rejected("padded_action", changed(input(approver), func(n *flow.Node) { n.Action = " review" })),
		rejected("role_without_id", changed(input(approver), func(n *flow.Node) { n.RoleID = 0 })),
		rejected("role_with_person", changed(input(approver), func(n *flow.Node) { n.PersonKey = "approver" })),
		rejected("person_with_role", changed(designated("approver", input(approver)), func(n *flow.Node) { n.RoleID = 5 })),
		rejected("person_without_key", changed(input(approver), func(n *flow.Node) { n.Mode, n.PersonKey = "PERSON", "" })),
		rejected("manager_with_role", changed(managed([]string{"approver"}, input(approver)), func(n *flow.Node) { n.RoleID = 5 })),
		rejected("manager_with_person", changed(managed([]string{"approver"}, input(approver)), func(n *flow.Node) { n.PersonKey = "approver" })),
		rejected("unknown_mode", changed(input(approver), func(n *flow.Node) { n.Mode = "TEAM" })),
		rejected("duplicate_member_id", input(approver, member(person(2, "clone"), 9))),
	})
}

// via 描述一条委托代理候选。
func via(m, agent Member, d flow.Delegation) flow.Candidate {
	return flow.Candidate{Principal: m.Actor, Assignee: agent.Actor, PrincipalAllowed: m.Allowed,
		AssigneeAllowed: agent.Allowed, Delegation: &d}
}

// granted 给筛选依据附上一条委托。
func granted(d flow.Delegation, in Input) Input {
	in.Delegations = append(in.Delegations, d)
	return in
}

// grant 生成一条从 from 到 to、自核权时刻起一小时有效的已批准委托。
func grant(from, to flow.Actor) flow.Delegation {
	return timed(from, to, at, at.Add(time.Hour))
}

// timed 生成一条指定有效期的已批准委托，租户、账套、事项、节点和范围都与判定请求一致。
func timed(from, to flow.Actor, start, end time.Time) flow.Delegation {
	return flow.Delegation{TenantID: 1, BookID: 12, BusinessCode: "move", NodeCode: "review", Scope: []string{"one", "two"},
		Principal: from, Delegate: to, Start: start, End: end, Approved: true}
}

// misses 列出各自只偏离一项命中条件的改动，每一项都使委托不再适用。
var misses = []struct {
	label  string                 // 用例名。
	change func(*flow.Delegation) // 对合规委托的一处改动。
}{
	{"revoked", func(d *flow.Delegation) { d.Approved = false }},
	{"other_tenant", func(d *flow.Delegation) { d.TenantID++ }},
	{"other_book", func(d *flow.Delegation) { d.BookID++ }},
	{"other_business", func(d *flow.Delegation) { d.BusinessCode = "other" }},
	{"other_node", func(d *flow.Delegation) { d.NodeCode = "confirm" }},
	{"other_scope", func(d *flow.Delegation) { d.Scope = []string{"two"} }},
	{"other_principal", func(d *flow.Delegation) { d.Principal = person(9, "stranger") }},
	{"missing_start", func(d *flow.Delegation) { d.Start = time.Time{} }},
	{"not_started", func(d *flow.Delegation) { d.Start = at.Add(time.Nanosecond) }},
	{"ends_at_now", func(d *flow.Delegation) { d.End = at }},
	{"missing_end", func(d *flow.Delegation) { d.End = time.Time{} }},
}

// 应办人命中已批准的委托时只生成代理候选，不再补默认本人；委托人须回避时代理也不能办理。
func TestBuildDelegated(t *testing.T) {
	// owner 是经办人本人的另一个账号。
	approver, agent, owner := member(person(2, "approver"), 5), member(person(3, "agent")), member(person(5, "creator"), 5)
	runCases(t, []routeCase{
		resolved("delegated_to_agent", agent.Actor,
			granted(grant(approver.Actor, agent.Actor), input(approver, agent)), via(approver, agent, grant(approver.Actor, agent.Actor))),
		blocked("delegator_must_be_independent",
			granted(grant(owner.Actor, agent.Actor), input(owner, agent)), flow.ErrForbidden, via(owner, agent, grant(owner.Actor, agent.Actor))),
	})
}

// 委托须同时命中批准、租户、账套、事项、节点、范围、委托人和有效期，任一不符仍由本人办理。
func TestBuildDelegationMisses(t *testing.T) {
	approver, agent := member(person(2, "approver"), 5), member(person(3, "agent"))
	var cases []routeCase
	// 每条用例只改坏一项命中条件。
	for _, m := range misses {
		d := grant(approver.Actor, agent.Actor)
		m.change(&d)
		cases = append(cases, resolved(m.label, approver.Actor, granted(d, input(approver, agent)), own(approver)))
	}
	runCases(t, cases)
}

// 有效期左闭右开：起点当刻命中，终点前一纳秒仍命中。
func TestBuildDelegationTime(t *testing.T) {
	approver, agent := member(person(2, "approver"), 5), member(person(3, "agent"))
	runCases(t, []routeCase{
		resolved("starts_at_now", agent.Actor, granted(timed(approver.Actor, agent.Actor, at, at.Add(time.Hour)), input(approver, agent)),
			via(approver, agent, timed(approver.Actor, agent.Actor, at, at.Add(time.Hour)))),
		resolved("started_earlier", agent.Actor, granted(timed(approver.Actor, agent.Actor, at.Add(-time.Hour), at.Add(time.Hour)), input(approver, agent)),
			via(approver, agent, timed(approver.Actor, agent.Actor, at.Add(-time.Hour), at.Add(time.Hour)))),
		resolved("ends_one_nanosecond_later", agent.Actor, granted(timed(approver.Actor, agent.Actor, at, at.Add(time.Nanosecond)), input(approver, agent)),
			via(approver, agent, timed(approver.Actor, agent.Actor, at, at.Add(time.Nanosecond)))),
	})
}

// 受托人必须是同一有效成员且仍有资格，代理缺人、换绑或失权时不得回退本人。
func TestBuildAgentUnavailable(t *testing.T) {
	approver, agent := member(person(2, "approver"), 5), member(person(3, "agent"))
	// 受托人换绑后的账号：成员和人员相同，绑定号已变。
	rebound := member(flow.Actor{MemberID: 3, BindingID: 99, PersonKey: "agent"})
	// 失去完整授权的两位。
	dApprover, dAgent := disallowed(approver), disallowed(agent)
	runCases(t, []routeCase{
		blocked("agent_missing", granted(grant(approver.Actor, agent.Actor), input(approver)), flow.ErrNoApprover),
		blocked("agent_rebound", granted(grant(approver.Actor, agent.Actor), input(approver, rebound)), flow.ErrNoApprover),
		blocked("agent_lost_authority", granted(grant(approver.Actor, agent.Actor), input(approver, dAgent)),
			flow.ErrForbidden, via(approver, dAgent, grant(approver.Actor, agent.Actor))),
		blocked("principal_lost_authority", granted(grant(dApprover.Actor, agent.Actor), input(dApprover, agent)),
			flow.ErrForbidden, via(dApprover, agent, grant(dApprover.Actor, agent.Actor))),
	})
}

// 多条适用委托不得随便挑一条；只有其中一位应办人命中委托时，另一位仍生成本人。
func TestBuildDelegationAmbiguous(t *testing.T) {
	approver, agent, helper := member(person(2, "approver"), 5), member(person(3, "agent")), member(person(4, "helper"), 5)
	// 同一位委托人委托给两个人；helper 也持有角色，但没有以他为委托人的委托。
	two := granted(grant(approver.Actor, agent.Actor), input(approver, agent, helper))
	two.Delegations = append(two.Delegations, grant(approver.Actor, helper.Actor))
	// 同一条委托出现两次。
	twice := granted(grant(approver.Actor, agent.Actor), input(approver, agent))
	twice.Delegations = append(twice.Delegations, grant(approver.Actor, agent.Actor))
	runCases(t, []routeCase{
		blocked("two_delegates", two, flow.ErrAmbiguous, via(approver, agent, two.Delegations[0]),
			via(approver, helper, two.Delegations[1]), own(helper)),
		blocked("same_delegate_twice", twice, flow.ErrAmbiguous,
			via(approver, agent, twice.Delegations[0]), via(approver, agent, twice.Delegations[1])),
		blocked("agent_and_other_member", granted(grant(approver.Actor, agent.Actor), input(approver, agent, helper)),
			flow.ErrAmbiguous, via(approver, agent, grant(approver.Actor, agent.Actor)), own(helper)),
		resolved("missing_agent_leaves_other_member", helper.Actor,
			granted(grant(approver.Actor, agent.Actor), input(approver, helper)), own(helper)),
	})
}

// 同一自然人的两个账户之间即使有已批准委托，也不能借代理身份办理，且不回退本人。
func TestBuildDelegationSelfReview(t *testing.T) {
	// 只有第一个账号持有角色，第二个账号是同一自然人的另一账户。
	first, second := member(person(2, "approver"), 5), member(person(7, "approver"))
	runCases(t, []routeCase{
		blocked("same_person_delegated", granted(grant(first.Actor, second.Actor), input(first, second)),
			flow.ErrForbidden, via(first, second, grant(first.Actor, second.Actor))),
	})
}

// 身份不完整的成员既不能作为应办人，也不能作为受托人。
func TestBuildBrokenIdentity(t *testing.T) {
	// 绑定号为零的成员，虽然持有角色，但不算有效成员。
	broken := member(flow.Actor{MemberID: 8, BindingID: 0, PersonKey: "approver"}, 5)
	approver := member(person(2, "approver"), 5)
	runCases(t, []routeCase{
		blocked("broken_target", input(broken), flow.ErrNoApprover),
		blocked("broken_agent", granted(grant(approver.Actor, broken.Actor), input(approver, broken)), flow.ErrNoApprover),
		resolved("broken_member_ignored", approver.Actor, input(approver, broken), own(approver)),
	})
}
