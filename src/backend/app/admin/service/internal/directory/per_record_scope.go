// 原单、任务、处置和执行都按照冻结的每家公司与任职门店核对同一动作。
package directory

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// pairScope 账号、代理或多个角色均不能把一侧许可当成两侧。
func (t *approvalTicket) pairScope(m *scopeproof.Colleague, q policy.Request) bool {
	if t.body.Pair == nil {
		return true
	}
	p := t.body.Term
	if p == nil || p.Resolution == nil || len(t.body.Pair.Scope) == 0 {
		return false
	}
	a := p.Resolution
	if t.partyRoot(m.Person) == t.partyRoot(a.FromKey) || t.partyRoot(m.Person) == t.partyRoot(a.ToKey) {
		return false
	}
	return t.pairAuthority(m, q) != ""
}

// pairAuthority 各范围只选一份完整来源，按稳定键取首条，和授权行返回顺序无关。
func (t *approvalTicket) pairAuthority(m *scopeproof.Colleague, q policy.Request) string {
	var selected []string
	for _, w := range t.body.Pair.Scope {
		company := t.team.CompanyKeys[w.Company]
		if company == "" || w.Book != q.Book {
			return ""
		}
		// 公司和具体门店逐份查，不能把两条字段不齐的记录拼成授权。
		a, b := t.pairLeaf(m, q, "COMPANY", company), t.pairLeaf(m, q, "STORE", w.Store)
		if a == "" || b == "" {
			return ""
		}
		selected = append(selected, a, b)
	}
	if len(selected) == 0 {
		return ""
	}
	return orgDigest(selected)
}

// pairLeaf 使用当前组织和授权目录，只取本次动作与字段都满足的一行。
func (t *approvalTicket) pairLeaf(m *scopeproof.Colleague, q policy.Request, kind, key string) string {
	items := personnelItems(t.team.Catalog)
	var refs []string
	for _, r := range m.Rows {
		it := items[r.ItemID]
		if r.Kind != kind || r.Key != key || r.Group != "" || it.Action != q.Action {
			continue
		}
		// 核对标准用途后才能采用授权编号。
		p, err := scopecatalog.NormalizeProfile(it.Profile)
		q.Objects = []string{r.ObjectID}
		if err == nil && p.Node == q.Node && approvalAllowed(q, p, r) {
			refs = append(refs, orgDigest(r, p))
		}
	}
	if len(refs) == 0 {
		return ""
	}
	return slices.Min(refs)
}

// pairGrant 按批准时真实绑定复验全范围，原职责和当前绑定必须同时成立。
func (t *approvalTicket) pairGrant(member uint32, action string) (per.ProfileGrant, error) {
	m := t.team.Members[member]
	if m == nil {
		return per.ProfileGrant{}, ErrForbidden
	}
	op, node, state := "entry", "submit", "DRAFT"
	if strings.HasPrefix(action, "APPROVE_") {
		op, node, state = "approve", "approve", "PENDING"
	}
	if !t.permit(m, op, node, state) {
		return per.ProfileGrant{}, ErrForbidden
	}
	// 按原工作列明审批不得遗漏的授权范围。
	g := per.ProfileGrant{Actor: m.Person, Member: int64(member), Binding: m.BindingID, Action: action,
		Authority: t.pairAuthority(m, t.approvalRequest(m, op, node, state))}
	for _, j := range t.pair.facts.Jobs {
		g.Works = append(g.Works, j.ID)
	}
	return g, nil
}
