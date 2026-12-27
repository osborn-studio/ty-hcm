// 换卡待核来源在全团队内逐人复算，避开本人、提交和代理关系。
package directory

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/per"
)

// CardCheckers 同一授权必须覆盖全部工作和卡面五项，局部授权不能相加。
func (p *ProfileSession) CardCheckers(subject, maker string, works []ProfileWork) []per.ProfileGrant {
	p.cardMaker = maker
	fields := []string{"name", "bank.name", "bank.number", "bank.holder", "bank.photo"}
	scope := GrantScope{Action: "checkCard", Subject: subject, Works: works, Fields: fields}
	out := p.directGrants(p.x.me, scope)
	// 当前登录人的委托来源与其直授分开保留。
	if delegated, err := p.Grants("checkCard", subject, works, fields); err == nil {
		out = append(out, delegated...)
	}
	for _, member := range p.x.team.Members {
		if member.MembershipID == p.x.me.MembershipID {
			continue
		}
		out = append(out, p.directGrants(member, scope)...)
	}
	// 复核请求必须携带独立经办人，核对人不能自核。
	// 团队映射顺序不得影响入池依据。
	slices.SortFunc(out, func(a, b per.ProfileGrant) int {
		return strings.Compare(a.Authority, b.Authority)
	})
	return out
}
