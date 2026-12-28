// 人事、目录、管理账套和组织命令使用同一套平台锁。调用方在现有事务内继续核验业务。
package roles

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// LockPersonnel 调用前不得持有业务锁。按账号升序、开户登录名、企业控制行取写锁，返回锁内企业版本。
// Related 必须无副作用，重读出现变化时调用方只能回滚并从头查键，禁止在当前事务补锁。
func LockPersonnel(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) (int64, error) {
	if a.UserID == 0 || a.TenantID == 0 {
		return 0, ErrForbidden
	}
	v, _, err := lockPersonnel(ctx, tx, a, op)
	if err == nil && a.BookID > 0 {
		rememberPersonnel(ctx, tx, personnelOwner{tenant: a.TenantID, book: a.BookID, user: a.UserID, member: a.MembershipID, epoch: a.Epoch})
	}
	return v, err
}

// resolveLockName 只处理调用方提供的动态登录名解析，不改变原有账号锁顺序。
func resolveLockName(ctx context.Context, tx *ent.Tx, op *AccountOperation) error {
	if op.ResolveUsername == nil {
		return nil
	}
	name, err := op.ResolveUsername(ctx, tx)
	if err != nil {
		return err
	}
	op.Username = name
	return nil
}

// lockPersonnel 人员与服务来源分别校验后共享同一段账号及企业锁。
func lockPersonnel(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) (int64, []uint32, error) {
	// 登录名由同一事务内的当前计划给出，避免使用锁外过期计划。
	if err := resolveLockName(ctx, tx, &op); err != nil {
		return 0, nil, err
	}
	ids, err := op.workAccounts(ctx, tx)
	if err != nil {
		return 0, nil, err
	}
	if err = op.lockIdentities(ctx, tx, a, ids); err != nil {
		return 0, nil, err
	}
	// 先取得企业控制行，再重读存在跨账号依赖的命令。
	v, err := guard(ctx, tx, a.TenantID, true)
	if err != nil || op.Related == nil {
		return v, ids, err
	}
	current, err := op.workAccounts(ctx, tx)
	if err == nil && !slices.Equal(ids, current) {
		return 0, nil, ErrWorkSetChanged
	}
	return v, ids, err
}

// lockIdentities 账号和创建时的登录名始终位于企业控制行之前。
func (op AccountOperation) lockIdentities(ctx context.Context, tx *ent.Tx, a Actor, ids []uint32) error {
	if a.UserID == 0 && op.Related == nil {
		return nil
	}
	if err := lockAccounts(ctx, tx, a, ids...); err != nil {
		return err
	}
	if op.Username != "" {
		return lockLogin(ctx, tx, a.TenantID, op.Username)
	}
	return nil
}

// workAccounts 每次都复制一份发现的账号，避免回调复用切片覆盖首次结果。
func (op AccountOperation) workAccounts(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	targets := []uint32{op.TargetID}
	if op.Related == nil {
		return targets, nil
	}
	ids, err := op.Related(viewer.NewSystemViewerContext(ctx), tx)
	return append(targets, ids...), err
}
