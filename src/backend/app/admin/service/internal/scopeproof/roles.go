// 成员角色投影只提供必要条件，仍须逐条匹配当前分配。
package scopeproof

import (
	"time"

	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// verifyRoles 从绑定成员出发批量加载角色，不读取其他成员。
func (s *reader) verifyRoles() error {
	k := s.k
	links, err := s.db.MembershipRole.Query().Where(membershiprole.TenantID(k.TenantID), membershiprole.MembershipID(k.MembershipID),
		assignmenttime.Current(k.At, 0), membershiprole.RoleIDGT(0)).All(s.ctx)
	if err != nil || len(links) == 0 {
		return err
	}
	// 角色的截止时刻也限制本人可见时间。
	s.roleEnds = make(map[int64]*time.Time)
	ids := make([]uint32, 0, len(links))
	for _, link := range links {
		s.roleEnds[int64(*link.RoleID)] = link.EndAt
		ids = append(ids, *link.RoleID)
	}
	return s.loadRoles(ids)
}

// loadRoles 排除系统管理预设，平台与企业的角色状态须同时满足。
func (s *reader) loadRoles(ids []uint32) error {
	q := s.db.Role.Query().Where(role.TenantID(s.k.TenantID), role.TypeEQ(role.TypeTenant),
		role.StatusEQ(role.StatusOn), role.DeletedAtIsNil(), role.CodeNEQ("platform:admin"), role.CodeNEQ(""), role.NameNEQ(""))
	// 团队需要全部有效业务角色，个人必须限定实际成员投影。
	if ids != nil {
		q.Where(role.IDIn(ids...))
	}
	rows, err := q.Select(role.FieldID, role.FieldName).All(s.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	return s.loadProfiles(rows)
}

// loadProfiles 平台只保留粗粒度关系，仍须核对企业扩展有效。
func (s *reader) loadProfiles(rows []*ent.Role) error {
	names := make(map[int64]string)
	keys := make([]int64, 0, len(rows))
	// 平台角色标识为企业扩展主键。
	for _, row := range rows {
		names[int64(row.ID)] = *row.Name
		keys = append(keys, int64(row.ID))
	}
	// 同一企业仅启用且未归档的扩展有效。
	profiles, err := s.db.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(s.k.TenantID)),
		hcmroleprofile.IDIn(keys...), hcmroleprofile.ArchivedAtIsNil(), hcmroleprofile.State("ENABLED"), hcmroleprofile.KindIn("PRESET", "CUSTOM")).All(s.ctx)
	if err != nil {
		return err
	}
	s.roleNames = make(map[int64]string)
	for _, p := range profiles {
		s.roleNames[p.ID] = names[p.ID]
	}
	return nil
}

// currentAssignments 分配必须锁定本次人员关联和所属企业成员。
func (s *reader) currentAssignments() ([]*ent.HcmAssignment, error) {
	// 只有直授时不生成空的角色集合查询。
	if len(s.roleNames) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(s.roleNames))
	for id := range s.roleNames {
		ids = append(ids, id)
	}
	k := s.k
	return s.db.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(k.TenantID)),
		hcmassignment.MembershipID(int64(k.MembershipID)), hcmassignment.BindingID(s.binding),
		hcmassignment.RoleIDIn(ids...), hcmassignment.ValidFromLTE(k.At), hcmassignment.ValidUntilGT(k.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(k.At))).All(s.ctx)
}

// selectBook 没有唯一启用账套时不自动选择。
func (s *reader) selectBook() (bool, error) {
	rows, err := s.currentAssignments()
	if err != nil || len(rows) == 0 && len(s.direct) == 0 {
		return false, err
	}
	q := s.enabledBooks(rows)
	if s.k.BookID != 0 {
		q.Where(hcmbook.ID(s.k.BookID))
	}
	// 未选账的原模式保留单账套校验。
	books, err := q.Limit(2).All(s.ctx)
	if err != nil || len(books) != 1 {
		return false, err
	}
	s.book = books[0]
	s.filterBook(rows)
	return true, nil
}

// enabledBooks 所有候选均来自同一成员有效分配和本企业已启用的账套。
func (s *reader) enabledBooks(rows []*ent.HcmAssignment) *ent.HcmBookQuery {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.BookID)
	}
	for _, d := range s.direct {
		if d.Effect == "ALLOW" {
			ids = append(ids, d.BookID)
		}
	}
	return s.db.HcmBook.Query().Where(hcmbook.TenantID(int64(s.k.TenantID)), hcmbook.IDIn(ids...), hcmbook.Status("ENABLED"))
}

// filterBook 只保留该账套的分配，其他账套不参与允许或拒绝。
func (s *reader) filterBook(rows []*ent.HcmAssignment) {
	s.assignments = make(map[int64]*ent.HcmAssignment)
	for _, row := range rows {
		if row.BookID == s.book.ID {
			s.assignments[row.ID] = row
		}
	}
}
