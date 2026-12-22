// 本人范围核算与原账号、角色、授权、选账资格共享一次只读事务。
package identity

import (
	"context"

	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// Personal 返回前仍由 resolve 检查凭据是否在读取中被轮换。
func (m *Manager) Personal(ctx context.Context, token string) (scopeproof.Personal, error) {
	var result scopeproof.Personal
	_, err := m.resolve(ctx, token, &result)
	// 任何失败不携带读取中的字段。
	if err != nil {
		return scopeproof.Personal{}, err
	}
	return result, nil
}

// personal 先完成身份验证，避免候选计算失败使已选账套被永久误判失效。
func (m *Manager) personal(ctx context.Context, s *session, out *scopeproof.Personal) (Actor, error) {
	a, err := m.verified(ctx, s)
	// 失败或未选时不读取其他账套资料。
	if err != nil {
		return Actor{}, err
	}
	// 仅查验本次登录的原选择，无法核算时不使选择永久失效。
	if err = m.personalZone(ctx, s, out); err != nil {
		return Actor{}, err
	}
	// 只有原核权链复核通过的选择才能进入业务读取。
	a, err = m.choose(ctx, a, s)
	if err != nil {
		return Actor{}, err
	}
	if !a.ContextCurrent() {
		return Actor{}, roles.ErrForbidden
	}
	return a, m.readPersonal(ctx, a, out)
}

// personalZone 只在选账模式核验已有选择，默认模式或待选均不下发账套。
func (m *Manager) personalZone(ctx context.Context, s *session, out *scopeproof.Personal) error {
	// 原装配和未选账的登录没有可查的选中账套。
	if !m.selection || s.choice == nil || !s.choice.Current(s.choice.id) {
		return nil
	}
	zone, err := scopeproof.BookZone(ctx, m.db, s.tenantID, s.choice.id)
	// 配置与存储错误只向上返回受控服务错误。
	if err != nil {
		return ErrBookUnavailable
	}
	out.Zone = zone
	return nil
}

// readPersonal 沿用原装配对唯一业务账套的检查，整合模式限定服务端选择。
func (m *Manager) readPersonal(ctx context.Context, a Actor, out *scopeproof.Personal) error {
	k := scopeproof.Key{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, At: m.now().UTC()}
	// 已选账套必须有能核算的同账依据。
	if a.SelectionEnabled {
		if out.Zone == "" {
			return roles.ErrForbidden
		}
		k.BookID, k.Choice = a.BookID, a.Choice
	}
	out.BookID, out.At = k.BookID, k.At
	rows, err := scopeproof.Current(ctx, m.db, k)
	out.Rows = rows
	return err
}
