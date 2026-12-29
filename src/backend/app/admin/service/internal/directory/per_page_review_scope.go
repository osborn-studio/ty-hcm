// 核对处置只获最小定位，核对资格继续按原动作逐人重验。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// independent 回避本人、提出人及整条原单的历任经办与被代理人。
func (g *reviewSet) independent(m *scopeproof.Colleague) bool {
	if m == nil || m.Person == "" || m.BindingID == g.owners.docket.OwnerBindingID || g.owners.excluded(m.Person, g.aliases) {
		return false
	}
	key := fieldPerson(m.Person, g.aliases)
	for _, person := range g.excluded {
		if person != "" && key == fieldPerson(person, g.aliases) {
			return false
		}
	}
	return key != ""
}

// authorized 未处于本人门店范围的核对组整项不返回。
func (g *reviewSet) authorized() bool {
	return g.row.RevisionNo > 0 && g.independent(g.me) && (g.resolvePermit("recover") || g.resolvePermit("exception_return"))
}

// resolvePermit 所有受影响门店须具备同一处置动作，不能借核对权处置。
func (g *reviewSet) resolvePermit(action string) bool {
	for _, id := range g.stores {
		store := fmt.Sprint(id)
		q := g.approvalRequest(g.me, action, "approve", "BLOCKED")
		q.Objects = []string{g.issuedObject(store)}
		if q.Objects[0] == "" || !g.storePermit(g.me, q, store) {
			return false
		}
	}
	return true
}

// blocked 名单与原册采用动态路由，原池核对只在全部来源失效时列为受阻。
func (g *reviewSet) blocked() bool {
	if g.kind == "OPENING" || g.kind == "OLD_STAFF" {
		return len(g.dynamic()) == 0
	}
	return !slices.ContainsFunc(g.pools, g.live)
}

// live 校验本代来源和实际人，旧账号、旧绑定均不可继续。
func (g *reviewSet) live(p *ent.HcmPerTaskPool) bool {
	m := g.team.Members[uint32(p.MemberID)]
	if !g.independent(m) || m.Person != p.ActorKey || m.BindingID != p.BindingID {
		return false
	}
	if g.kind == "NAME" {
		return liveNamePool(p, g.scopedNameSources(m, g.stores))
	}
	return g.liveCard(m, p)
}

// dynamic 复用原核对人的独立授权；新获权人员直接进入原队列。
func (g *reviewSet) dynamic() []uint32 {
	var ids []uint32
	for id, m := range g.team.Members {
		if !g.independent(m) {
			continue
		}
		if g.kind == "OLD_STAFF" && g.oldChecker(m) || g.kind == "OPENING" && g.openingChecker(m) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// oldChecker 资格须同时具备原店历史资料、新店核对和原件用途。
func (g *reviewSet) oldChecker(m *scopeproof.Colleague) bool {
	s := *g.staff
	s.me = m
	x, err := s.decodeOldStaff(g.owners.docket)
	return err == nil && x.allowed(false)
}

// openingChecker 同一人须覆盖本组的全部门店。
func (g *reviewSet) openingChecker(m *scopeproof.Colleague) bool {
	d, f := g.owners.docket, g.opening
	allowed := g.staff.read(m).openingStores("enroll_check")
	for _, store := range g.stores {
		if allowed[fmt.Sprint(store)] == 0 {
			return false
		}
	}
	return f.Facts == d.BasisDigest && f.Actor != m.Person && f.covered(allowed, d.OrgID)
}

// independentRedispatch 原入口允许处置人恢复已无合格来源的组，不能代经办补证。
func (t *approvalTicket) independentRedispatch(q *api.PersonnelApprovalAction) bool {
	if q.Action != "REDISPATCH" || q.NameDocument != nil || len(q.NameSupplements) != 0 || t.owners == nil || t.me == nil {
		return false
	}
	if q.RevisionNo != fmt.Sprint(t.Value.Number) || q.ExpectedVersion != fmt.Sprint(t.Value.Version) || q.Generation != t.Value.Generation {
		return false
	}
	g, err := t.locateReview(t.record.ID, "NAME", 0)
	return err == nil && g.blocked() && g.resolvePermit("recover")
}
