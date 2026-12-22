// Package flowroute 按冻结节点从当前成员中筛出待审候选，再交给 flow.Resolve 统一判定。
// 本包只做纯计算，不接数据库，也不保存任何流程状态；成员、角色、主管和委托由调用方在同一事务内核实。
package flowroute

import (
	"slices"
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/flow"
)

// 节点的三种解析方式，含义与 flow.Node 一致。
const (
	roleMode    = "ROLE"
	managerMode = "MANAGER"
	personMode  = "PERSON"
)

// Member 是一位已核实的成员及其当前资格。
type Member struct {
	Actor   flow.Actor // 成员身份，含当前账号与人员的绑定。
	RoleIDs []uint32   // 当前有效的角色编号。
	Allowed bool       // 对本事项和范围拥有完整授权。
}

// Input 是一次候选筛选的全部依据。
type Input struct {
	Base        flow.Resolution   // 实时判定请求，其中已有候选不沿用。
	Node        flow.Node         // 冻结规则中的节点。
	Members     []Member          // 当前成员及其有效角色。
	Managers    []string          // 已核实的主管稳定人员键。
	Delegations []flow.Delegation // 已批准的委托。
}

// Build 按节点配置筛出全部应办人并组装候选，回避、歧义和最终权限交 flow.Resolve 判定。
// 结果保留 in.Base 除候选外的字段，候选全部新建；节点不合规或成员编号重复时返回零值和 flow.ErrInvalid。
// 本函数不修改入参的切片和指针，结果也不随入参之后的修改而变化。
func Build(in Input) (flow.Resolution, error) {
	// 节点与目标节点不一致、目标混用或成员快照自相矛盾时不生成候选。
	if !validNode(in.Base, in.Node) || duplicateMember(in.Members) {
		return flow.Resolution{}, flow.ErrInvalid
	}
	// 其余字段原样保留，候选从空集合开始组装。
	out := in.Base
	out.Candidates = make([]flow.Candidate, 0, len(in.Members))
	// 逐位应办人生成候选。
	for _, m := range in.targets() {
		out.Candidates = append(out.Candidates, in.candidates(m)...)
	}
	return out, nil
}

// candidates 为一位应办人生成候选：命中已批准的委托时只生成代理候选，否则只生成本人。
func (in Input) candidates(m Member) []flow.Candidate {
	var agents []flow.Candidate
	// 只要有一条委托命中，就不再补默认本人。
	hit := false
	for _, d := range in.Delegations {
		// 跳过未命中当前应办人的委托。
		if !hits(d, in.Base, m.Actor) {
			continue
		}
		hit = true
		// 受托人须仍是同一有效成员，缺人时生成不了代理，也不回退本人。
		if agent, ok := in.agent(d.Delegate); ok {
			agents = append(agents, delegated(m, agent, d))
		}
	}
	// 没有任何命中的委托时只生成本人。
	if !hit {
		return []flow.Candidate{self(m)}
	}
	return agents
}

// hits 判明委托是否对当前应办人适用：已批准，且租户、账套、事项、节点、范围、委托人和有效期全部命中。
func hits(d flow.Delegation, base flow.Resolution, principal flow.Actor) bool {
	return d.Approved && d.TenantID == base.TenantID && d.BookID == base.BookID &&
		d.BusinessCode == base.BusinessCode && d.NodeCode == base.NodeCode && slices.Contains(d.Scope, base.ScopeKey) &&
		d.Principal == principal && !d.Start.IsZero() && !base.At.Before(d.Start) && base.At.Before(d.End)
}

// agent 查找与委托受托人完全一致的有效成员，成员编号、人员键和绑定号都须相同。
func (in Input) agent(delegate flow.Actor) (Member, bool) {
	for _, m := range in.Members {
		// 换绑或换了人员都不再是核准时的受托人。
		if valid(m.Actor) && m.Actor == delegate {
			return m, true
		}
	}
	return Member{}, false
}

// delegated 生成代理候选：委托人是应办人，实办人是受托人，双方各取自己的资格，委托另存一份副本。
func delegated(m, agent Member, d flow.Delegation) flow.Candidate {
	return flow.Candidate{Principal: m.Actor, Assignee: agent.Actor, PrincipalAllowed: m.Allowed,
		AssigneeAllowed: agent.Allowed, Delegation: clone(d)}
}

// clone 深拷贝一条委托并返回其指针，范围切片另行复制，结果不随入参之后的修改而变化。
func clone(d flow.Delegation) *flow.Delegation {
	copied := d
	copied.Scope = slices.Clone(d.Scope)
	return &copied
}

// targets 返回节点指向的有效成员，保持成员快照的顺序，同一自然人的不同账号不去重。
func (in Input) targets() []Member {
	var picked []Member
	// 身份不完整的成员不能作为应办人。
	for _, m := range in.Members {
		// 只保留节点确实指向的成员。
		if valid(m.Actor) && in.aims(m) {
			picked = append(picked, m)
		}
	}
	return picked
}

// aims 判明节点是否指向该成员。
func (in Input) aims(m Member) bool {
	switch in.Node.Mode {
	case roleMode:
		return slices.Contains(m.RoleIDs, in.Node.RoleID)
	case personMode:
		return m.Actor.PersonKey == in.Node.PersonKey
	case managerMode:
		return slices.Contains(in.Managers, m.Actor.PersonKey)
	}
	return false
}

// self 生成应办人本人办理的候选，双方资格都取该成员的完整授权。
func self(m Member) flow.Candidate {
	return flow.Candidate{Principal: m.Actor, Assignee: m.Actor, PrincipalAllowed: m.Allowed, AssigneeAllowed: m.Allowed}
}

// validNode 与 flow 的节点规则一致：编号有效且等于目标节点，动作非空，三种解析方式各只携带一种目标。
func validNode(base flow.Resolution, n flow.Node) bool {
	// 节点必须指向正在判定的节点并要求明确的动作。
	if !present(n.Code, 64) || n.Code != base.NodeCode || !present(n.Action, 64) {
		return false
	}
	// 各解析方式互斥，不同目标不得混用。
	switch n.Mode {
	case roleMode:
		return n.RoleID > 0 && n.PersonKey == ""
	case managerMode:
		return n.RoleID == 0 && n.PersonKey == ""
	case personMode:
		return n.RoleID == 0 && present(n.PersonKey, 64)
	}
	return false
}

// present 与 flow 对稳定键的要求一致：非空、无前后空白、UTF-8 有效且不超过 limit 个字符。
func present(value string, limit int) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}

// valid 与 flow 对身份的要求一致：成员、绑定和人员键齐全。
func valid(a flow.Actor) bool {
	return a.MemberID > 0 && a.BindingID > 0 && present(a.PersonKey, 64)
}

// duplicateMember 判明成员编号是否重复，同一编号出现两次即视为快照自相矛盾。
func duplicateMember(members []Member) bool {
	seen := map[uint32]bool{}
	// 逐个登记，遇到已出现的编号即为重复。
	for _, m := range members {
		// 同一成员只允许出现一次，同一自然人的不同账号编号不同，不受影响。
		if seen[m.Actor.MemberID] {
			return true
		}
		seen[m.Actor.MemberID] = true
	}
	return false
}
