// 审批身份、门店范围与委托校验。
package flow

import (
	"slices"
	"time"
)

const (
	// ErrForbidden 表示未获完整授权或触发自然人回避。
	ErrForbidden BizException = "FLOW_FORBIDDEN"
	// ErrNoApprover 表示没有可解析的主管或节点成员。
	ErrNoApprover BizException = "FLOW_NO_APPROVER"
	// ErrAmbiguous 表示多个候选仍有冲突。
	ErrAmbiguous BizException = "FLOW_AMBIGUOUS"
	// ErrVaultUnavailable 表示说明密封设施尚未由受控启动链装配。
	ErrVaultUnavailable BizException = "FLOW_VAULT_UNAVAILABLE"
)

// Actor 是一个已核验的成员及其当时的自然人关联。
type Actor struct {
	MemberID  uint32 // 当前企业成员。
	BindingID int64  // 账号与人员关联版本。
	PersonKey string // 同一自然人跨账号稳定键。
}

// valid 判断能否可靠识别身份。
func (a Actor) valid() bool {
	return a.MemberID > 0 && a.BindingID > 0 && present(a.PersonKey, 64)
}

// Delegation 保存对应委托版本的适用范围及当时两人的绑定。
type Delegation struct {
	TenantID     uint32    // 所属企业。
	BookID       int64     // 所属账套。
	BusinessCode string    // 批准的事项。
	NodeCode     string    // 节点。
	Scope        []string  // 实际批准的范围键。
	Principal    Actor     // 核准时的委托人。
	Delegate     Actor     // 核准时的受托人。
	Start        time.Time // 含开始。
	End          time.Time // 不含结束。
	Approved     bool      // 核准证据完整且未被撤销。
}

// Candidate 是按冻结节点和当前关系批量筛选出的候选。授权标志必须对应本次完整对象。
type Candidate struct {
	Principal        Actor       // 当前应办人。
	Assignee         Actor       // 当前实际办理人。
	PrincipalAllowed bool        // 委托人对本事项和范围拥有完整授权。
	AssigneeAllowed  bool        // 实办人对本事项和范围拥有完整授权。
	Delegation       *Delegation // 无委托时两身份必须完全相同。
}

// Resolution 表示指定节点的实时判定请求。经办及提交自然人键取冻结值。
type Resolution struct {
	TenantID     uint32      // 企业。
	BookID       int64       // 账套。
	BusinessCode string      // 业务。
	NodeCode     string      // 目标节点。
	ScopeKey     string      // 当前业务范围键。
	OwnerKey     string      // 经办自然人。
	SubmitterKey string      // 提交自然人。
	At           time.Time   // 核权时刻。
	Candidates   []Candidate // 已按节点配置过滤的候选集合。
}

// matches 要求已核委托的身份、事项、范围和时间全部命中。
func (d Delegation) matches(r Resolution, c Candidate) bool {
	return d.Approved && d.TenantID == r.TenantID && d.BookID == r.BookID &&
		d.BusinessCode == r.BusinessCode && d.NodeCode == r.NodeCode && slices.Contains(d.Scope, r.ScopeKey) &&
		d.Principal == c.Principal && d.Delegate == c.Assignee && d.Principal.PersonKey != d.Delegate.PersonKey &&
		!d.Start.IsZero() && !r.At.Before(d.Start) && r.At.Before(d.End)
}

// independent 对委托双方和直接审批逐人核实，与账号是否相同无关。
func (r Resolution) independent(a Actor) bool {
	return a.valid() && a.PersonKey != r.OwnerKey && a.PersonKey != r.SubmitterKey
}

// eligible 验证有效人员关联及自审冲突。
func (c Candidate) eligible(r Resolution) bool {
	// 双方都要有该事项的权限。
	if !c.PrincipalAllowed || !c.AssigneeAllowed || !r.independent(c.Principal) || !r.independent(c.Assignee) {
		return false
	}
	// 非委托情形只能本人办理。
	if c.Delegation == nil {
		return c.Principal == c.Assignee
	}
	return c.Delegation.matches(r, c)
}

// valid 无法验证任何关键身份或时刻时不进行指派。
func (r Resolution) valid() bool {
	return r.TenantID > 0 && r.BookID > 0 && !r.At.IsZero() && present(r.ScopeKey, 64) &&
		present(r.BusinessCode, 64) && present(r.NodeCode, 64) && present(r.OwnerKey, 64) && present(r.SubmitterKey, 64)
}

// Resolve 确保节点可唯一指派。没有合法候选时保留受阻原因。
func Resolve(r Resolution) (Actor, error) {
	// 配置缺失与所有人均需回避分别处理。
	if !r.valid() {
		return Actor{}, ErrInvalid
	}
	// 主管关系缺失。
	if len(r.Candidates) == 0 {
		return Actor{}, ErrNoApprover
	}
	return singleCandidate(r)
}

// singleCandidate 不能随机挑选多条有效委托。
func singleCandidate(r Resolution) (Actor, error) {
	var selected Actor
	// 解析同一节点，不随机采用任意一条候选。
	for _, c := range r.Candidates {
		// 过滤未获权人选。
		if !c.eligible(r) {
			continue
		}
		// 多条满足条件的委托或指派依据需要人工消解。
		if selected.valid() {
			return Actor{}, ErrAmbiguous
		}
		selected = c.Assignee
	}
	// 无人可办时不生成活动任务。
	if !selected.valid() {
		return Actor{}, ErrForbidden
	}
	return selected, nil
}
