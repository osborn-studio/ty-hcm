// 原审批人按已保存的决定复验，禁止用新候选替补批准人。
package per

import (
	"slices"
	"strings"
)

// ProfileDelegation 同一次代理的委托关系与委托人完整身份。
type ProfileDelegation struct {
	ID        int64  // 原委托记录
	Member    int64  // 委托人成员
	Binding   int64  // 委托人绑定
	Epoch     int64  // 委托人绑定代次
	Authority string // 委托人授权依据
}

// ApprovalKey 从业务原修订取得的唯一定位，禁止跨账套、跨动作借批准。
type ApprovalKey struct {
	Tenant   int64  // 企业
	Book     int64  // 办理账套
	Revision int64  // 被批准的修订
	Kind     string // 姓名、证件、合并或拆回
}

// SavedApproval 只读审批回执，缺项不能从当前身份推补。
type SavedApproval struct {
	Key   ApprovalKey  // 原批准业务
	ID    int64        // 原审批记录
	Grant ProfileGrant // 批准时冻结的双方及权限
}

// ApprovalArchive 在办理事务内读取 b02 已持久化的实际批准记录。
type ApprovalArchive interface {
	// ReadApproved 仅读原修订，查询条件不包含当前人，不读候选池。
	ReadApproved(ApprovalKey) (SavedApproval, error)
}

// Matches 每次办理、续办和重试均回查冻结事实，不缓存前一次结论。
func (k ApprovalKey) Matches(source ApprovalArchive, current ProfileGrant) bool {
	if source == nil || k.Tenant <= 0 || k.Book <= 0 || k.Revision <= 0 || k.Kind == "" || !current.completeGrant() {
		return false
	}
	record, err := source.ReadApproved(k)
	if err != nil || record.ID <= 0 || record.Key != k {
		return false
	}
	// 当前授权和回避仍须由业务按本次全部范围重验。
	return record.Grant.SameAuthority(current)
}

// SameAuthority 复用提交、换卡和批准双方的代次、授权与委托凭据比对。
func (old ProfileGrant) SameAuthority(current ProfileGrant) bool {
	if !old.completeGrant() || !current.completeGrant() {
		return false
	}
	return old.Member == current.Member && old.Binding == current.Binding && old.Epoch == current.Epoch &&
		old.Actor == current.Actor && old.Principal == current.Principal && old.Delegation == current.Delegation &&
		old.Authority == current.Authority && old.Action == current.Action && SameProfileWorks(old.Works, current.Works) &&
		SameProfileWorks(old.PrincipalWorks, current.PrincipalWorks)
}

// SameProfileWorks 工作按编号排序比较，保留原数组与重复次数，不改写历史回执。
func SameProfileWorks(old, current []int64) bool {
	a, b := slices.Clone(old), slices.Clone(current)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// completeGrant 直接办理不带任何委托，代理办理须有双方绑定代次。
func (g ProfileGrant) completeGrant() bool {
	if g.Epoch <= 0 || g.Member <= 0 || g.Binding <= 0 || !independentPerson(g.Actor) || strings.TrimSpace(g.Authority) == "" {
		return false
	}
	d := g.Delegation
	if g.Principal == "" {
		return d == (ProfileDelegation{}) && len(g.PrincipalWorks) == 0
	}
	// 双方只需各自覆盖本次办理的全部工作，按动作在业务入口复核。
	return independentPerson(g.Principal) && d.ID > 0 && d.Member > 0 && d.Binding > 0 && d.Epoch > 0 && strings.TrimSpace(d.Authority) != ""
}
