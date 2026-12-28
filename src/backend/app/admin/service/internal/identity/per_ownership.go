// 已核对人的历史资格只能在当前主库复验，不能产生登录令牌。
package identity

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// OwnershipChecker 以原成员、账号、代次和账套复验核对人，供用户管理重新解析写权。
func OwnershipChecker(ctx context.Context, tx *ent.Tx, prior Actor) (Actor, error) {
	row, err := tx.User.Query().Where(user.ID(prior.UserID), user.TenantID(prior.TenantID), user.UsernameNotNil()).Only(ctx)
	if err != nil {
		return Actor{}, err
	}
	// 不复用复核人的登录选择，核对人必须仍能进入原账套。
	prior.Username = *row.Username
	prior.Choice = &BookContext{id: prior.BookID}
	view := &Manager{db: tx.Client(), selection: true, now: time.Now}
	current, err := view.confirmChoice(ctx, prior)
	if err != nil || !current.ContextCurrent() || current.BookID != prior.BookID {
		return Actor{}, ErrBookForbidden
	}
	return current, nil
}
