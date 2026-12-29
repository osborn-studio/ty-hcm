// 依据公司在当前树上的业务编码、主核算账套与真实人员关系复核资格。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	st "go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"time"
)

// loadStores 当前账套只接受已核准的主核算范围。
func (s *fieldSession) loadStores() error {
	stores, err := s.fieldStores()
	if err != nil {
		return err
	}
	s.stores = stores[s.company]
	if len(s.stores) == 0 {
		return roles.ErrNotFound
	}
	slices.Sort(s.stores)
	return nil
}

// fieldStores 按公司汇总已授权门店，总部也可单设。
func (s *fieldSession) fieldStores() (map[string][]uint32, error) {
	x := rosterSession{workSession: s.workSession}
	x.access.q.Tenant = int64(s.Actor.TenantID)
	if err := x.organization(); err != nil {
		return nil, err
	}
	if err := x.books(); err != nil {
		return nil, err
	}
	// 门店归属以企业当地日为准，不能套用服务进程时区。
	day, err := orgclock.Day(s.Now, x.org.Zone)
	if err != nil {
		return nil, err
	}
	tree, err := orgperiod.At(x.org.Nodes, x.org.Root, day)
	if err != nil {
		return nil, err
	}
	s.tree = tree
	s.orgProof = orgDigest(x.sources, day)
	return s.visibleStores(s.fieldUnits(&x, tree, day))
}

// visibleStores 影响核对保留全公司范围，菜单、指定和单店操作仍只开放登录账套的组织。
func (s *fieldSession) visibleStores(units map[string][]uint32) (map[string][]uint32, error) {
	all, err := s.includeEmployers(units)
	if err != nil {
		return nil, err
	}
	s.companyStores = all[s.company]
	visible := map[string][]uint32{}
	for key, ids := range all {
		for _, id := range ids {
			if s.primary[id] == s.Actor.BookID {
				visible[key] = append(visible[key], id)
			}
		}
	}
	return visible, nil
}

// fieldUnits 门店主账缺损也保留该店，不能由此缩小公司版影响。总部单独核算时才作为业务门店。
func (s *fieldSession) fieldUnits(x *rosterSession, tree map[uint32]orgperiod.Node, day string) map[string][]uint32 {
	out := map[string][]uint32{}
	s.primary = map[uint32]int64{}
	for id, node := range tree {
		company := fieldCompany(tree, id)
		if node.Status != "ON" || company == "" {
			continue
		}
		s.primary[id] = primaryFieldBook(x, id, day)
		if s.primary[id] > 0 || node.Kind != "COMPANY" {
			out[company] = append(out[company], id)
		}
	}
	return out
}

// fieldCompany 总部及门店沿已核准上级追溯到最近的公司。
func fieldCompany(nodes map[uint32]orgperiod.Node, id uint32) string {
	kind := nodes[id].Kind
	if kind != "STORE" && kind != "COMPANY" && kind != "SINGLE" {
		return ""
	}
	// 已由 orgperiod.At 校验唯一根和无环结构。
	for id != 0 {
		n := nodes[id]
		if n.Kind == "COMPANY" || n.Kind == "SINGLE" {
			return n.Code
		}
		id = n.ParentID
	}
	return ""
}

// primaryFieldBook 同日必须有唯一主核算覆盖，无从认定时留空。
func primaryFieldBook(x *rosterSession, id uint32, day string) int64 {
	start, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return 0
	}
	main, _ := x.bookPartitions()
	span := orgfacts.Period{From: day, Until: start.AddDate(0, 0, 1).Format(time.DateOnly)}
	a := orgfacts.Assignment{TenantID: x.Actor.TenantID, OrgID: id, Period: span}
	links, err := per.ExpandBooks(a, x.org, "HR", main)
	if err != nil || len(links) != 1 || links[0].Period != span {
		return 0
	}
	return links[0].BookID
}

// loadStewards 快照仅保留有效的原绑定，停用、换绑及离职均不占人数。
func (s *fieldSession) loadStewards() error {
	if err := s.loadFieldPeople([]string{s.company}); err != nil {
		return err
	}
	// 办理人自身必须仍具有效的实名绑定。
	if s.people[s.Actor.MembershipID] == "" {
		return ErrForbidden
	}
	var err error
	s.current, err = s.Tx.HcmPerStewardship.Query().Where(st.TenantID(int64(s.Actor.TenantID)), st.CompanyKey(s.company), st.EndedAtIsNil()).Order(ent.Asc(st.FieldID)).All(s.ctx)
	if err != nil {
		return err
	}
	s.countStewards()
	return nil
}

// countStewards 不同账号指向同一根时只计一次，不自动换绑。
func (s *fieldSession) countStewards() {
	s.active = map[uint32]string{}
	seen := map[string]bool{}
	for _, r := range s.current {
		id := uint32(r.MemberID)
		key := s.people[id]
		if key != "" && key == r.ActorKey && !seen[key] && s.team.Members[id].BindingID == r.BindingID {
			s.active[id], seen[key] = key, true
		}
	}
}

// loadFieldPeople 先归并同人再核雇佣，目录成员没有正式档案也能按管理员指定办理。
func (s *fieldSession) loadFieldPeople(companies []string) error {
	day, err := orgclock.Day(s.Now, s.team.Book.TimeZone)
	if err != nil {
		return err
	}
	s.day = day
	people, err := s.Tx.HcmPerPerson.Query().Where(p.TenantID(int64(s.Actor.TenantID))).Select(p.FieldID, p.FieldPersonKey, p.FieldCanonicalID, p.FieldState).All(s.ctx)
	if err != nil {
		return err
	}
	// 先还原全部有效别名，防止同一人以多个账号占用核准名额。
	s.aliases, err = perstore.AliasMap(people)
	if err != nil {
		return err
	}
	if err = s.loadJobs(people, companies); err != nil {
		return err
	}
	return s.indexPeople()
}

// indexPeople 每个账套从自己的团队和当地日期独立建表。菜单未选公司，按任期另核。
func (s *fieldSession) indexPeople() error {
	s.people = map[uint32]string{}
	for id, m := range s.team.Members {
		key := fieldPerson(m.Person, s.aliases)
		if key == "" {
			return ErrConflict
		}
		if s.company == "" || !s.departed(fieldJob{s.company, key}) {
			s.people[id] = key
		}
	}
	return nil
}

// fieldPerson 拒绝循环别名。
func fieldPerson(key string, aliases map[string]string) string {
	for range len(aliases) + 1 {
		if aliases[key] == "" {
			return key
		}
		key = aliases[key]
	}
	return ""
}

// fieldJob 公司内的独立自然人。
type fieldJob struct {
	company string // 公司键
	person  string // 归并后的自然人
}

// loadJobs 同一自然人在各公司独立归集雇佣期间，不按登录账套日期预先剔除。
func (s *fieldSession) loadJobs(people []*ent.HcmPerPerson, companies []string) error {
	rows, err := s.Tx.HcmPerEmployment.Query().Where(e.TenantID(int64(s.Actor.TenantID)), e.EmployerKeyIn(companies...)).
		Select(e.FieldPersonID, e.FieldEmployerKey, e.FieldValidFrom, e.FieldValidUntil).All(s.ctx)
	if err != nil {
		return err
	}
	roots := map[int64]string{}
	for _, person := range people {
		roots[person.ID] = fieldPerson(person.PersonKey, s.aliases)
	}
	// 同人的旧档和返聘共用归并后的自然人键。
	s.jobs = map[fieldJob][]*ent.HcmPerEmployment{}
	for _, job := range rows {
		key := fieldJob{job.EmployerKey, roots[job.PersonID]}
		if key.person == "" {
			return ErrConflict
		}
		s.jobs[key] = append(s.jobs[key], job)
	}
	return nil
}

// departed 存在雇佣记录时，只要任一段覆盖当前账套日就仍在职。无档案的目录成员沿用原指定规则。
func (s *fieldSession) departed(key fieldJob) bool {
	for _, job := range s.jobs[key] {
		if job.ValidFrom.Format(time.DateOnly) <= s.day && (job.ValidUntil == nil || job.ValidUntil.Format(time.DateOnly) > s.day) {
			return false
		}
	}
	return len(s.jobs[key]) > 0
}
