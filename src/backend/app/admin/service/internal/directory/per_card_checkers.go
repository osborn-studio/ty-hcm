// 换卡待核来源在全团队内逐人复算，避开本人、提交和代理关系。
package directory

import (
	"cmp"
	"go-wind-admin/app/admin/service/internal/flow"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/per"
)

// CardCheckers 同一授权必须覆盖全部工作和卡面五项，局部授权不能相加。
func (p *ProfileSession) CardCheckers(subject, maker string, works []ProfileWork) ([]per.ProfileGrant, error) {
	p.cardMaker = maker
	scope := profileGrantQuery{action: "checkCard", subject: subject, works: works, fields: cardCheckFields()}
	// 委托一次加载，全团队只在内存中匹配双方资格。
	if err := p.x.approvalDelegates(); err != nil {
		return nil, err
	}
	var out []per.ProfileGrant
	for _, m := range p.x.team.Members {
		direct := p.directGrants(m, scope)
		out = append(out, p.delegatedGrants(m, direct, scope)...)
	}
	// 同一来源只派发一次，同人有多份来源时核看和确认使用相同顺序。
	slices.SortFunc(out, compareCardGrant)
	return slices.CompactFunc(out, func(a, b per.ProfileGrant) bool { return compareCardGrant(a, b) == 0 }), nil
}

// cardCheckFields 换卡只允许按用途核对五项，原件用途仅限卡照。
func cardCheckFields() map[string]string {
	return map[string]string{"name": "read", "bank.name": "read", "bank.number": "read", "bank.holder": "read", "bank.photo": "original"}
}

// compareCardGrant 稳定区分代理和直授来源，受委托的核对任务独立留痕。
func compareCardGrant(a, b per.ProfileGrant) int {
	return cmp.Or(cmp.Compare(a.Member, b.Member), cmp.Compare(a.Binding, b.Binding), strings.Compare(a.Actor, b.Actor),
		strings.Compare(b.Principal, a.Principal), strings.Compare(a.Authority, b.Authority))
}

// delegatedScope 委托按批准节点及实际门店逐一核对，不能把一店委托用于另一店。
func delegatedScope(d flow.Delegation, scope profileGrantQuery) bool {
	if scope.action != "checkCard" {
		return d.NodeCode == scope.action
	}
	if d.NodeCode != "card" && d.NodeCode != scope.action {
		return false
	}
	for _, w := range scope.works {
		if !slices.Contains(d.Scope, w.Object) {
			return false
		}
	}
	return true
}
