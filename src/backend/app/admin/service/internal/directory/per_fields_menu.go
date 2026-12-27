// 菜单只提供资格提示，进入页面后按每家公司重新核定。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	st "go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
)

// CanManageFields 只开放已具备密封设施的部署。菜单协商头不参与授权。
func (a SelfAccess) CanManageFields(ctx context.Context) (bool, error) {
	if fieldReader(ctx, int64(a.User.TenantID), 0) == nil {
		return false, nil
	}
	// 配置密钥不能替代负责人任期和成员资格。
	ok, err := personnelWork(ctx, a, personnelReadOnly, func(x *workSession) (*bool, error) {
		if err := x.loadWorkTeam(Workflow{User: a.User}, false); err != nil {
			return nil, err
		}
		// 当前成员已被过滤时不展示配置入口，不能沿用上次菜单。
		if x.me == nil {
			return nil, nil
		}
		s := fieldSession{workSession: x}
		result, err := s.fieldMenu()
		return &result, err
	})
	return ok != nil && *ok, err
}

// fieldMenu 批量查授权内的企业、主核算组织、任期、雇佣与归并身份。
func (s *fieldSession) fieldMenu() (bool, error) {
	rows, err := s.Tx.HcmPerStewardship.Query().Where(st.TenantID(int64(s.Actor.TenantID)), st.MemberID(int64(s.me.MembershipID)), st.BindingID(s.me.BindingID), st.EndedAtIsNil()).All(s.ctx)
	if err != nil || len(rows) == 0 {
		return false, err
	}
	companies := make([]string, 0, len(rows))
	for _, row := range rows {
		companies = append(companies, row.CompanyKey)
	}
	return s.activeAssignment(rows, companies)
}

// activeAssignment 同时匹配当前身份、任期、账套和组织。
func (s *fieldSession) activeAssignment(rows []*ent.HcmPerStewardship, companies []string) (bool, error) {
	left, err := s.loadFieldPeople(companies)
	if err != nil {
		return false, err
	}
	units, err := s.fieldStores()
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if len(units[row.CompanyKey]) > 0 && s.people[s.me.MembershipID] == row.ActorKey && !left[fieldJob{row.CompanyKey, row.ActorKey}] {
			return true, nil
		}
	}
	return false, nil
}
