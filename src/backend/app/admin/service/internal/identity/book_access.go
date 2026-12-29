// 账套候选按同一次授权读取判定，选中后收窄角色。
package identity

import (
	"cmp"
	"context"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// choose 仅初次登录可以直达唯一候选，选中资格变动不能静默跳转。
func (m *Manager) choose(ctx context.Context, a Actor, s *session) (Actor, error) {
	if !m.selection {
		return a, nil
	}
	if err := m.options(ctx, &a); err != nil {
		return Actor{}, err
	}
	// 撤权后的旧选择不会因候选重新出现而自动恢复。
	a.bindChoice(s)
	for _, b := range a.Books {
		if a.Choice.Current(b.ID) {
			return m.enter(ctx, a, b)
		}
	}
	return pending(a), nil
}

// pending 丢失资格即撤销已签发的上下文，再次获得授权也必须重新选账。
func pending(a Actor) Actor {
	if a.Choice.id != 0 {
		a.Choice.retire()
	}
	a.Admin = false
	a.Roles = nil
	a.MustReselect = a.Choice.retired.Load()
	a.ManagementState = "UNASSIGNED"
	if len(a.Books) > 0 {
		a.ManagementState = "SELECTION_REQUIRED"
	}
	return a
}

// enter 管理资格只从所选账套读取，角色还需重验对应账套的有效分配。
func (m *Manager) enter(ctx context.Context, a Actor, b BookOption) (Actor, error) {
	a.BookID, a.ManagementBookName, a.Admin = b.ID, b.Name, b.Admin
	a.ManagementState = "ACTIVE"
	a.restrictAdmin()
	// 初核未留下任何角色，选账后的交集也只能为空，直授仍须在业务层另验。
	if len(a.Roles) == 0 {
		a.Roles = nil
		return a, nil
	}
	return m.retainBookRoles(ctx, a)
}

// retainBookRoles 仅保留原有双重核验通过且账套匹配的启用角色。
func (m *Manager) retainBookRoles(ctx context.Context, a Actor) (Actor, error) {
	ids, err := m.granted(ctx, a)
	if err != nil {
		return Actor{}, ErrBookUnavailable
	}
	// 角色标识和原会话编码必须同时匹配。
	var codes []string
	err = m.db.Role.Query().Where(role.TenantIDEQ(a.TenantID), role.IDIn(ids...), role.CodeIn(a.Roles...)).
		Select(role.FieldCode).Scan(ctx, &codes)
	if err != nil {
		return Actor{}, ErrBookUnavailable
	}
	slices.Sort(codes)
	a.Roles = slices.Compact(codes)
	return a, nil
}

// restrictAdmin 仅业务候选不展示其他账套的管理角色。
func (a *Actor) restrictAdmin() {
	if !a.Admin {
		a.Roles = slices.DeleteFunc(a.Roles, func(code string) bool { return code == "platform:admin" })
	}
}

// bindChoice 只为首次签发且唯一候选的登录自动选择。
func (a *Actor) bindChoice(s *session) {
	a.SelectionEnabled = true
	a.Choice = s.choice
	if a.Choice == nil {
		a.Choice = &BookContext{}
		if len(a.Books) == 1 {
			a.Choice.id = a.Books[0].ID
		}
	}
}

// options 管理资格与业务候选按稳定编号合并，同一账套只展示一次。
func (m *Manager) options(ctx context.Context, a *Actor) error {
	k := scopeproof.Key{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, At: m.now(), Epoch: a.Epoch}
	books, err := scopeproof.BusinessBooks(ctx, m.db, k)
	if err != nil {
		return ErrBookUnavailable
	}
	known := make(map[int64]bool, len(a.Books))
	for _, b := range a.Books {
		known[b.ID] = true
	}
	// 业务范围不会产生管理能力，也不会覆盖已有管理资格。
	for _, b := range books {
		if !known[b.ID] {
			a.Books = append(a.Books, BookOption{ID: b.ID, Name: b.Name})
		}
	}
	slices.SortFunc(a.Books, func(x, y BookOption) int { return cmp.Compare(x.ID, y.ID) })
	return nil
}
