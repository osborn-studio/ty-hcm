// 历史归属按照已核准的当前映射展示，旧编号筛选仍执行原字段授权。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/roles"
)

// resolvePeople 原始雇佣和工号仍挂在原人员上，只调整名册展示与计数。
func (f *rosterFacts) resolvePeople(people []*ent.HcmPerPerson) error {
	var ids []int64
	for _, p := range people {
		f.people[p.ID] = p
		if p.CanonicalID != nil {
			ids = append(ids, *p.CanonicalID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return f.loadRoots(ids, people)
}

// loadRoots 保留人也必须在本企业中。
func (f *rosterFacts) loadRoots(ids []int64, people []*ent.HcmPerPerson) error {
	// 同一企业内批量回读映射目标。
	rows, err := f.Tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(f.access.q.Tenant), hcmperperson.IDIn(ids...),
		hcmperperson.State("ACTIVE")).All(f.ctx)
	if err != nil {
		return err
	}
	for _, p := range rows {
		f.people[p.ID] = p
	}
	return f.attachRoots(people)
}

// attachRoots 拒绝不完整的映射，不通过历史索引扩大跨账访问。
func (f *rosterFacts) attachRoots(people []*ent.HcmPerPerson) error {
	f.previous = map[int64]string{}
	for _, p := range people {
		if p.CanonicalID == nil {
			continue
		}
		// 只接受单级已生效的合并。
		root := f.people[*p.CanonicalID]
		if root == nil || root.State != "ACTIVE" || p.State != "MERGED" || root.OriginBookID != p.OriginBookID {
			return roles.ErrConflict
		}
		f.previous[p.ID] = p.PersonNo
		f.people[p.ID] = root
	}
	return nil
}

// rememberNumber 历史号仅用于已允许的原文精确筛选，不参与展示或重新计数。
func (f *rosterFacts) rememberNumber(n *ent.HcmPerIdentifier) {
	if n.ReplacedBy == nil {
		f.numbers[n.PersonID] = append(f.numbers[n.PersonID], n)
	} else if n.ValueKey == f.query.StaffNo {
		f.former[n.PersonID] = append(f.former[n.PersonID], n)
	}
}

// oldNumber 同人同公司同段才可按更正前号码回查。
func (f *rosterFacts) oldNumber(n *ent.HcmPerIdentifier) string {
	for _, old := range f.former[n.PersonID] {
		if old.Namespace == n.Namespace && old.ValidFrom.Equal(n.ValidFrom) && old.SourceKey == n.SourceKey {
			return old.ValueKey
		}
	}
	return ""
}

// matchesFilter 旧人员号只返回被更正的雇佣记录。
func (f rosterFact) matchesFilter(key, query, value string) bool {
	return query == "" || value == query || key == "personNo" && query == f.oldPerson || key == "staffNo" && query == f.oldStaff
}

// resolveActor 绑定仍按原登录键验证，资料判定使用同批核实的有效根，防止合并后以别名自办。
func (f *rosterFacts) resolveActor(people []*ent.HcmPerPerson) {
	for _, p := range people {
		if p.PersonKey == f.access.q.Actor {
			root := f.people[p.ID]
			f.access.q.Actor = root.PersonKey
			f.sources = append(f.sources, orgDigest(p.ID, p.Version, root.ID, root.Version))
			return
		}
	}
}
