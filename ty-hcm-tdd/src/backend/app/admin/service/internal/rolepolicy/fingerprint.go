// 预览只冻结业务事实。动态取时和授权文件的排列不改变审批意图。
package rolepolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// fingerprint 主键排序后提取未截止事实，禁止将成员条件替换成相同人数的另一个范围。
func (s *snapshot) fingerprint() error {
	catalog := map[string]any{}
	for i, c := range s.catalogs {
		entry, err := s.identity(c, s.books[i])
		if err != nil {
			return err
		}
		catalog[c.BookID] = entry
	}
	// 核对当前和预约范围的具体记录及修订。
	members, scopes, err := s.affected(s.books)
	if err != nil {
		return err
	}
	raw, err := json.Marshal([]any{s.TenantID, s.RoleID, s.UserID, s.profile, catalog, s.grants, members, scopes})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	s.view.Fingerprint = hex.EncodeToString(sum[:])
	return nil
}

// identity JSON 对象键按稳定标识有序编码，界面仍按核准文件原序呈现。
func (s *snapshot) identity(c scopecatalog.Catalog, book int64) ([]any, error) {
	items := map[string]any{}
	for _, it := range c.Items {
		objects := map[string]scopecatalog.Object{}
		for _, o := range it.Objects {
			objects[o.ID] = o
		}
		// 变更账套内的任一核准项、投影或真实菜单关系均需再次预览。
		profile, err := scopecatalog.NormalizeProfile(it.Profile)
		if err != nil {
			return nil, err
		}
		value := []any{it.Name, it.Resource, it.Action, objects, profile}
		if choice := s.choices[subject{book, it.ID}]; choice != nil {
			value = append(value, choice.link, s.projection[choice.link.PermissionID])
		}
		items[it.ID] = value
	}
	return []any{c.Version, c.ManagerKey(s.UserID), items}, nil
}

// affected 只读取本企业获准账套，预约与即时分配均要覆盖。
func (s *snapshot) affected(ids []int64) ([]*ent.HcmAssignment, []*ent.HcmMemberScope, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	a, err := s.tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(s.TenantID)), hcmassignment.BookIDIn(ids...),
		hcmassignment.RoleID(int64(s.RoleID)), hcmassignment.ValidUntilGT(s.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(s.At))).
		Order(ent.Asc(hcmassignment.FieldID)).All(s.ctx)
	if err != nil {
		return nil, nil, err
	}
	// 身份分配未变时，成员范围也可单独变化。
	rows, err := s.tx.HcmMemberScope.Query().Where(hcmmemberscope.TenantID(int64(s.TenantID)), hcmmemberscope.BookIDIn(ids...),
		hcmmemberscope.RoleID(int64(s.RoleID)), hcmmemberscope.ValidUntilGT(s.At),
		hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(s.At))).
		Order(ent.Asc(hcmmemberscope.FieldID)).All(s.ctx)
	return a, rows, err
}
