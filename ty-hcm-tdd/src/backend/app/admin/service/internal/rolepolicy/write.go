// 核准完整期望模板，缺少可转授目录的账套和受保护职责不参与差异写入。
package rolepolicy

import (
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"slices"
	"strings"
	"unicode/utf8"
)

// selectRules 在首笔写入之前核实每个事项且禁止重复。
func (s *snapshot) selectRules(desired []Rule) error {
	selected := map[subject]Rule{}
	for _, r := range desired {
		k := subject{r.BookID, r.ItemID}
		c := s.choices[k]
		if c == nil {
			return roles.ErrForbidden
		}
		// 只接受当前版本且未过期的完整意图。
		if _, seen := selected[k]; seen || !r.Until.After(s.At) || len(r.ObjectIDs) == 0 {
			return roles.ErrInvalid
		}
		if c.source != r.SourceVersion {
			return roles.ErrConflict
		}
		selected[k] = r
	}
	return s.changes(selected)
}

// changes 只允许在管理人已核准的事项内清空未再选择的上限。
func (s *snapshot) changes(selected map[subject]Rule) error {
	for _, k := range s.order {
		if err := s.plan(s.choices[k], selected[k]); err != nil {
			return err
		}
	}
	return nil
}

// plan 不写入未变化的授权，保留原授权编号、范围及审计依赖。
func (s *snapshot) plan(c *choice, next Rule) error {
	before := c.current
	if next.ItemID == "" {
		if before.ItemID == "" {
			return nil
		}
		next = before
		next.ObjectIDs = nil
	}
	// 按目录原序比较完整条件。
	ids, objects, err := c.resolve(next.ObjectIDs)
	if err != nil {
		return err
	}
	if slices.Equal(before.ObjectIDs, ids) && before.Until.Equal(next.Until) {
		return nil
	}
	// 通过上限修订撤销或调整，绝不直接修改成员分配。
	s.items = append(s.items, platform(c.item))
	s.updates = append(s.updates, scopelimit.Input{TenantID: int64(s.TenantID), RoleID: int64(s.RoleID), BookID: next.BookID,
		Resource: c.item.Resource, Action: c.item.Action, At: s.At, Until: next.Until.UTC(), Reason: s.Reason, Objects: objects, Profile: c.item.Profile})
	return nil
}

// resolve 禁止跨事项拼接、重复或者使用未获授权的对象。
func (c *choice) resolve(selected []string) ([]string, []scopelimit.Object, error) {
	wanted := map[string]bool{}
	for _, id := range selected {
		if id == "" || wanted[id] {
			return nil, nil, roles.ErrInvalid
		}
		wanted[id] = true
	}
	// 按核准目录次序落库。
	var ids []string
	var objects []scopelimit.Object
	for _, o := range c.item.Objects {
		if !wanted[o.ID] {
			continue
		}
		ids = append(ids, o.ID)
		objects = append(objects, c.object(o))
	}
	if len(objects) != len(wanted) {
		return nil, nil, roles.ErrForbidden
	}
	return ids, objects, nil
}

// persist 提交前由上层重新校验管理权和预览依赖，内部不单独提交。
func (s *snapshot) persist() error {
	if len(s.updates) == 0 {
		return nil
	}
	if s.Reason == "" || strings.TrimSpace(s.Reason) != s.Reason || strings.ContainsRune(s.Reason, 0) || !utf8.ValidString(s.Reason) || utf8.RuneCountInString(s.Reason) > 500 {
		return roles.ErrInvalid
	}
	// 按真实目录权限和菜单编号组装受控修订。
	links, err := scopeitem.EnsureBatch(s.ctx, s.tx, s.items)
	if err != nil {
		return err
	}
	for i, item := range s.items {
		link, ok := links[item]
		if !ok {
			return roles.ErrConflict
		}
		s.updates[i].MenuID, s.updates[i].PermissionID = link.MenuID, link.PermissionID
	}
	return scopelimit.ApplyBatch(s.ctx, s.tx, s.updates)
}
