// 平台管理身份与业务可转授目录分别核准，缺失任一账套时禁止触碰其历史上限。
package rolepolicy

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"slices"
)

// role 由平台身份和企业扩展共同限定当前角色。
func (s *snapshot) role() error {
	r, err := s.tx.Role.Query().Where(role.ID(s.RoleID), role.TenantID(s.TenantID), role.TypeEQ(role.TypeTenant),
		role.DeletedAtIsNil(), role.CodeNEQ("")).Only(s.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.checkStatus(r)
}

// checkStatus 平台身份及启用状态要与企业角色记录一致。
func (s *snapshot) checkStatus(r *ent.Role) error {
	// 已归档记录仍可回读，历史权限不能再发布。
	p, err := s.tx.HcmRoleProfile.Query().Where(hcmroleprofile.ID(int64(s.RoleID)), hcmroleprofile.TenantID(int64(s.TenantID)),
		hcmroleprofile.KindIn("PRESET", "CUSTOM"), hcmroleprofile.StateIn("DRAFT", "ENABLED", "ARCHIVED", "DISABLED")).Only(s.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrNotFound
	}
	if err != nil {
		return err
	}
	// 管理预设不允许使用自定义角色替代。
	if p.State == "ENABLED" && (r.Status == nil || *r.Status != role.StatusOn) {
		return roles.ErrConflict
	}
	if *r.Code == "platform:admin" && (p.Kind != "PRESET" || r.IsProtected == nil || !*r.IsProtected) {
		return roles.ErrConflict
	}
	s.profile = p
	return nil
}

// authorize 外层已核对管理身份，此处重验目标账套归属、目录核准及管理人的自然人键。
func (s *snapshot) authorize() error {
	ids := slices.Clone(s.BookIDs)
	slices.Sort(ids)
	if len(ids) == 0 {
		return nil
	}
	// 不允许重复账套或用同名账套替代目标编号。
	if ids[0] <= 0 || len(slices.Compact(ids)) != len(ids) {
		return roles.ErrInvalid
	}
	n, err := s.db.HcmBook.Query().Where(hcmbook.TenantID(int64(s.TenantID)), hcmbook.IDIn(ids...), hcmbook.Status("ENABLED")).Count(s.ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return roles.ErrForbidden
	}
	return s.candidates(ids)
}

// candidates 一次读取所涉账套，核准目录只在当前映射内可选，文件损坏不降级为清空。
func (s *snapshot) candidates(ids []int64) error {
	cats, err := scopecatalog.LoadMany(s.TenantID, ids)
	if err != nil {
		return roles.ErrForbidden
	}
	if len(cats) == 0 {
		return nil
	}
	q := orgscope.Query{TenantID: s.TenantID, At: s.At, Books: ids}
	view, err := orgscope.Load(s.ctx, s.db, q)
	if err != nil {
		return err
	}
	for id, c := range cats {
		cats[id] = view.Catalog(c)
	}
	return s.managers(ids, cats)
}

// managers 缺少转授权的账套不提供目录，也不参与后续修订。
func (s *snapshot) managers(ids []int64, cats map[int64]scopecatalog.Catalog) error {
	person := ""
	for _, id := range ids {
		c := cats[id]
		key := c.ManagerKey(s.UserID)
		if key == "" {
			continue
		}
		// 不接受同一操作人在不同账套被核准为不同自然人。
		if person != "" && person != key {
			return roles.ErrForbidden
		}
		person = key
		s.books = append(s.books, id)
		s.catalogs = append(s.catalogs, c)
	}
	if person == "" {
		return nil
	}
	return s.binding(person)
}

// binding 未绑定员工的管理账号可以依据独立核准办理。
func (s *snapshot) binding(key string) error {
	rows, err := s.db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(s.UserID)),
		hcmpersonbinding.EndedAtIsNil()).Limit(2).All(s.ctx)
	if err != nil {
		return err
	}
	// 有预约或歧义时不把账号当成未绑定处理。
	if len(rows) > 1 || len(rows) == 1 && (rows[0].PersonKey != key || rows[0].BoundAt.After(s.At)) {
		return roles.ErrForbidden
	}
	return nil
}
