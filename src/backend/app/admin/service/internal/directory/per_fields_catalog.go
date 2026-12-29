// 资料权限入口按实际职责过滤公司和门店，沿用设置时的团队和组织核验。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	st "go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"maps"
	"slices"
)

// fieldCatalog 范围入口不加载任一公司的矩阵、原因或其他成员信息。
func (s *fieldSession) fieldCatalog() error {
	units, err := s.fieldStores()
	if err != nil {
		return err
	}
	keys := slices.Sorted(maps.Keys(units))
	terms, err := s.catalogTerms(keys)
	if err != nil {
		return err
	}
	// 门店归属和公司任期必须同时成立。
	for _, key := range keys {
		if s.maySetCompany(key, terms[key]) {
			s.companies = append(s.companies, s.companyChoice(key, units[key]))
		}
	}
	if len(s.companies) == 0 {
		return ErrForbidden
	}
	return nil
}

// catalogTerms 指定入口只验管理员资格，设置入口批量读取同公司现任名单以核对归并去重。
func (s *fieldSession) catalogTerms(keys []string) (map[string][]*ent.HcmPerStewardship, error) {
	if err := s.loadFieldPeople(keys); err != nil {
		return nil, err
	}
	if s.admin {
		return nil, nil
	}
	rows, err := s.Tx.HcmPerStewardship.Query().Where(st.TenantID(int64(s.Actor.TenantID)), st.CompanyKeyIn(keys...), st.EndedAtIsNil()).Order(ent.Asc(st.FieldID)).All(s.ctx)
	if err != nil {
		return nil, err
	}
	// 同一成员可负责多家公司，任期必须按公司独立认定。
	terms := map[string][]*ent.HcmPerStewardship{}
	for _, row := range rows {
		terms[row.CompanyKey] = append(terms[row.CompanyKey], row)
	}
	return terms, nil
}

// maySetCompany 复用任期校验，逐家公司排除离职和换绑。
func (s fieldSession) maySetCompany(key string, terms []*ent.HcmPerStewardship) bool {
	actor := s.people[s.Actor.MembershipID]
	if !matchKey(key) || actor == "" || s.departed(fieldJob{key, actor}) {
		return false
	}
	if s.admin {
		return true
	}
	s.current = terms
	s.people = maps.Clone(s.people)
	maps.DeleteFunc(s.people, func(_ uint32, person string) bool { return s.departed(fieldJob{key, person}) })
	s.countStewards()
	return s.active[s.Actor.MembershipID] != ""
}

// companyChoice 下属组织仅取登录账套主核算范围。
func (s *fieldSession) companyChoice(key string, ids []uint32) *api.FieldCompany {
	out := &api.FieldCompany{CompanyKey: key, Name: s.companyLabel(key)}
	for _, id := range ids {
		out.Stores = append(out.Stores, &api.FieldStore{OrgId: id, Name: s.tree[id].Name})
	}
	return out
}

// companyLabel 只有组织编码能确定名称，独立雇主无名称时不猜公司。
func (s *fieldSession) companyLabel(key string) string {
	for _, n := range s.tree {
		if n.Code == key && (n.Kind == "COMPANY" || n.Kind == "SINGLE") && n.Status == "ON" {
			return n.Name
		}
	}
	return data.MissingName
}
