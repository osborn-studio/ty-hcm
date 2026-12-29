package scopeproof

import (
	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"slices"
)

// grantRoles 只将平台成员实际持有的角色作为指派依据，权限另行判断。
func (x *teamReader) grantRoles() error {
	if err := x.businessRoles(); err != nil {
		return err
	}
	k := x.k
	rows, err := x.db.MembershipRole.Query().Where(membershiprole.TenantID(k.TenantID), membershiprole.MembershipIDGT(0),
		membershiprole.RoleIDGT(0), assignmenttime.Current(k.At, k.BookID)).All(x.ctx)
	if err != nil {
		return err
	}
	return x.indexRoles(rows)
}

// business 一次取本账套的有效分配，实际人员绑定和平台角色均须相符。
func (x *teamReader) business() error {
	k := x.k
	rows, err := x.db.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(k.TenantID)), hcmassignment.BookID(k.BookID),
		hcmassignment.ValidFromLTE(k.At), hcmassignment.ValidUntilGT(k.At), hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(k.At))).All(x.ctx)
	if err != nil {
		return err
	}
	// 显式拒绝始终保留，允许范围在统一岗位范围查询中再验来源。
	x.assignments = map[int64]*ent.HcmAssignment{}
	for _, v := range rows {
		s := x.readers[v.MembershipID]
		if s == nil || v.BindingID == nil || s.binding != *v.BindingID || s.roleNames[v.RoleID] == "" {
			continue
		}
		x.assignments[v.ID] = v
		s.assignments[v.ID] = v
	}
	return nil
}

// directs 直授可产生办理资格，不能自动构造正式指派。
func (x *teamReader) directs() error {
	k := x.k
	q := x.db.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(int64(k.TenantID)), hcmdirectgrant.BookID(k.BookID),
		hcmdirectgrant.ValidFromLTE(k.At), hcmdirectgrant.ValidUntilGT(k.At), hcmdirectgrant.Or(hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.RevokedAtGT(k.At))).
		Order(ent.Asc(hcmdirectgrant.FieldID))
	rows, err := grantbasis.DirectRows(x.ctx, q, k.At)
	if err != nil {
		return err
	}
	for _, v := range rows {
		s := x.readers[v.MembershipID]
		// 以绑定、成员和账号同时匹配团队身份。
		if s != nil && s.binding == v.BindingID && int64(s.k.UserID) == v.UserID {
			s.direct = append(s.direct, v)
		}
	}
	return nil
}

// project 对同一企业一次批量读取菜单、角色上限和个人范围，循环仅做内存判定。
func (x *teamReader) project() error {
	refs, err := x.directory(x.out.Catalog)
	if err != nil {
		return err
	}
	grants, err := x.currentGrants(x.book.ID)
	if err != nil {
		return err
	}
	rows, err := x.scopeRows(x.book.ID)
	if err != nil {
		return err
	}
	return x.evaluate(refs, grants, rows)
}

// assess 只合并目标成员的拒绝，不能让其他审批人的拒绝污染本人的权限。
func (s *reader) assess(refs references, all []*ent.HcmGrant, scopes []*ent.HcmMemberScope) ([]Row, error) {
	grants := s.assignedGrants(all)
	allowed, err := s.combine(refs, grants)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(s.personal)
	for _, sc := range scopes {
		if r, ok := s.row(sc, allowed[sc.GrantID]); ok {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, rowOrder)
	return out, nil
}

// indexRoles 正式角色归属按成员归集。
func (x *teamReader) indexRoles(rows []*ent.MembershipRole) error {

	for _, v := range rows {
		id, rid := *v.MembershipID, int64(*v.RoleID)
		s := x.readers[int64(id)]
		if s == nil || x.roleNames[rid] == "" || s.roleNames[rid] != "" {
			continue
		}
		s.roleNames[rid] = x.roleNames[rid]
		s.roleEnds[rid] = v.EndAt
		m := x.out.Members[id]
		m.Roles = append(m.Roles, *v.RoleID)
	}
	return nil

}

// evaluate 按成员独立核算授权及拒绝。
func (x *teamReader) evaluate(refs references, grants []*ent.HcmGrant, rows []*ent.HcmMemberScope) error {

	groups := map[int64][]*ent.HcmMemberScope{}
	for _, row := range rows {
		if a := x.assignments[row.AssignmentID]; a != nil {
			groups[a.MembershipID] = append(groups[a.MembershipID], row)
		}
	}
	for id, s := range x.readers {
		out, err := s.assess(refs, grants, groups[id])
		if err != nil {
			return err
		}
		x.out.Members[s.k.MembershipID].Rows = out
	}
	return nil

}

// assignedGrants 仅匹配实有分配的角色上限。
func (s *reader) assignedGrants(all []*ent.HcmGrant) []*ent.HcmGrant {

	valid := map[int64]bool{}
	for _, a := range s.assignments {
		valid[a.RoleID] = true
	}
	var grants []*ent.HcmGrant
	for _, g := range all {
		if valid[g.RoleID] {
			grants = append(grants, g)
		}
	}
	return grants
}
