// 查看名单也须覆盖本人的全部在职范围，不能只凭选账门店获权。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// actorRoots 登录人自身及其合并根均不能成为被核人或同名候选。
func (p *openingPage) actorRoots() (map[int64]bool, error) {
	rows, err := p.Tx.HcmPerPerson.Query().Where(person.TenantID(p.lookup.Tenant), person.PersonKey(p.access.q.Actor)).All(p.ctx)
	if err != nil {
		return nil, err
	}
	ids := map[int64]bool{}
	for _, row := range rows {
		ids[row.ID] = true
		if row.CanonicalID != nil {
			ids[*row.CanonicalID] = true
		}
	}
	return ids, nil
}

// excludeWorks 验证每位在册员工的现职范围，新增人员不需要反查现职。
func (p *openingPage) excludeWorks(items map[int64]*openingItem, denied, roots map[int64]bool) error {
	people := openingRoots(items, denied, roots)
	if len(people) == 0 {
		return nil
	}
	return p.filterAreas(items, denied, people)
}

// openingRoots 筛除本人组后收集现档标识。
func openingRoots(items map[int64]*openingItem, denied, roots map[int64]bool) []int64 {
	var people []int64
	for id, v := range items {
		if roots[v.f.Person] {
			denied[id] = true
		}
		if v.f.Person > 0 && !denied[id] {
			people = append(people, v.f.Person)
		}
	}
	return people
}

// filterAreas 现职主岗和人员范围整批匹配。
func (p *openingPage) filterAreas(items map[int64]*openingItem, denied map[int64]bool, people []int64) error {
	// 圈定本人、同名候选后再读取工作范围。
	q := data.OpeningFactQuery{Tenant: p.lookup.Tenant, At: p.Now}
	active, err := q.OpeningAreas(p.ctx, p.Tx, people)
	if err != nil {
		return err
	}
	// 先批量核实各账套当前授权，再逐人排除未覆盖的门店。
	books, err := p.pageBooks(active)
	if err != nil {
		return err
	}
	for id, v := range items {
		if !p.covers(books, active[v.f.Person]) {
			denied[id] = true
		}
	}
	return nil
}

// covers 本账套沿用原动作证明，其他账套使用独立目录。
func (p *openingPage) covers(books map[int64]*openingBookProof, areas []per.ActionArea) bool {
	for _, a := range areas {
		b := books[a.Book]
		if b == nil {
			return false
		}
		if _, ok := p.openingMatch(b, a, p.action); !ok {
			return false
		}
	}
	return true
}

// pageBooks 同一主体的跨账证明一次加载，拒绝项独立于各店的允许项。
func (p *openingPage) pageBooks(active map[int64][]per.ActionArea) (map[int64]*openingBookProof, error) {
	var all []per.ActionArea
	for _, v := range active {
		all = append(all, v...)
	}
	days, err := p.openingBookDays(all)
	if err != nil {
		return nil, err
	}
	// 绑定当前办理时刻，独立判定所有相关账套。
	a := p.Actor
	k := scopeproof.Key{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, At: p.Now}
	proofs, err := scopeproof.OpeningInspections(p.ctx, p.Tx.Client(), k)
	if err != nil {
		return nil, err
	}
	return p.pageProofs(days, proofs)
}

// pageProofs 每本账套使用自己的业务日，目录缺失时不授予访问。
func (p *openingPage) pageProofs(days map[int64]string, proofs map[int64]scopeproof.Inspection) (map[int64]*openingBookProof, error) {
	var ids []int64
	for id := range days {
		ids = append(ids, id)
	}
	cats, err := scopecatalog.LoadMany(p.Actor.TenantID, ids)
	if err != nil {
		return nil, err
	}
	// 仅加载已经匹配的账套目录。
	out := map[int64]*openingBookProof{}
	for id, c := range cats {
		q := p.access.q
		q.Book, q.Date = id, days[id]
		out[id] = &openingBookProof{cat: c, proof: proofs[id], q: q, items: personnelItems(c)}
	}
	return out, nil
}
