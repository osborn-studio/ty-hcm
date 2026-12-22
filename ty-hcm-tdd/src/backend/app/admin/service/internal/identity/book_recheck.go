// 受控写入在等待账号、企业锁后，使用本次事务重新验证选账资格。
package identity

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// RecheckBook 传入已完成身份解析的账号与当前事务客户端，不另开事务或重复加锁。
func RecheckBook(ctx context.Context, db *ent.Client, actor Actor) error {
	// 原版本继续沿用自身核准流程。
	if !actor.SelectionEnabled {
		return nil
	}
	// 待选、已切换、被撤销的请求一律拒绝。
	if !actor.ContextCurrent() {
		return ErrBookForbidden
	}
	// 未提供当前事务客户端不得使用缓存。
	if db == nil {
		return ErrBookUnavailable
	}
	// 固定本次复核时刻，与登录使用同一候选和范围判断。
	now := time.Now()
	view := &Manager{db: db, selection: true, now: func() time.Time { return now }}
	current, err := view.confirmChoice(ctx, actor)
	return actor.checkRetained(current, err)
}

// confirmChoice 重读成员和角色，不能由新的有效成员接管原会话。
func (m *Manager) confirmChoice(ctx context.Context, prior Actor) (Actor, error) {
	a, err := m.confirmAccount(ctx, prior)
	// 账号已失效或凭据不可用时停止复核。
	if err != nil {
		return Actor{}, err
	}
	a, err = m.forMember(ctx, a)
	// 企业关系或权限查询异常不得忽略。
	if err != nil {
		return Actor{}, err
	}
	// 只允许原成员使用原选择。
	if a.MembershipID == 0 || a.MembershipID != prior.MembershipID {
		return Actor{}, ErrUnauthenticated
	}
	return m.choose(ctx, a, &session{choice: prior.Choice})
}

// confirmAccount 账号状态、所属企业、凭据和身份代次都从当前事务读取。
func (m *Manager) confirmAccount(ctx context.Context, prior Actor) (Actor, error) {
	u, err := m.db.User.Query().Where(user.ID(prior.UserID), user.TenantID(prior.TenantID), user.Username(prior.Username),
		user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).Only(ctx)
	// 账号已删除或不再属于原企业时拒绝。
	if err != nil {
		return Actor{}, queryError(err)
	}
	account, err := m.accountFor(ctx, u)
	// 复用登录的账号锁定、企业到期和凭据状态检查。
	if err != nil {
		return Actor{}, err
	}
	return m.confirmEpoch(ctx, account.actor, prior.Epoch)
}

// confirmEpoch 身份代次变更后不能继续使用原操作人。
func (m *Manager) confirmEpoch(ctx context.Context, a Actor, epoch int64) (Actor, error) {
	version, err := m.loadStamp(ctx, a.UserID)
	// 身份依据不完整时不得以原值代替。
	if err != nil {
		return Actor{}, err
	}
	// 仅同一代次可继续复核候选。
	if version.epoch != epoch {
		return Actor{}, ErrUnauthenticated
	}
	a.Epoch = version.epoch
	return a, nil
}

// checkRetained 只核对原申请资格，复核异常不能降级放行。
func (prior Actor) checkRetained(current Actor, err error) error {
	// 身份已变化需重新授权，依赖不可用则提示重试。
	if err == ErrUnauthenticated {
		return ErrBookForbidden
	}
	// 不向外暴露数据源故障详情。
	if err != nil {
		return ErrBookUnavailable
	}
	// 选账后已切走或管理资格被撤回时拒绝。
	if !prior.ContextCurrent() || prior.BookID != current.BookID || prior.Admin && !current.Admin {
		return ErrBookForbidden
	}
	// 共享配置同时校验原管理组合，角色缺失也不得沿用旧权限。
	if !retainedManagement(prior.Books, current.Books) || !prior.retainsRoles(current) {
		return ErrBookForbidden
	}
	return nil
}

// retainsRoles 仅要求旧申请涉及的角色继续有效，新增角色不自动追加到申请。
func (prior Actor) retainsRoles(current Actor) bool {
	// 当前候选按角色编码排序。
	for _, role := range prior.Roles {
		// 任一旧角色失效都应按新授权重新办理。
		if _, ok := slices.BinarySearch(current.Roles, role); !ok {
			return false
		}
	}
	return true
}

// retainedManagement 一次比较已核准的管理账套集合，避免按账套重复查询。
func retainedManagement(prior, current []BookOption) bool {
	available := make(map[int64]bool, len(current))
	// 业务范围不得补足管理资格。
	for _, book := range current {
		available[book.ID] = book.Admin
	}
	// 无管理能力的普通候选之变化，不影响当前可办账套。
	for _, book := range prior {
		// 只核对曾获管理权的账套。
		if book.Admin && !available[book.ID] {
			return false
		}
	}
	return true
}
