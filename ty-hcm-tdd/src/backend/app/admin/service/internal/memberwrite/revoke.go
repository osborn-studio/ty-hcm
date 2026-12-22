// 成员角色撤销及冲突判定。
package memberwrite

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// revoke 关闭同账套目标开放段，并按其他账套剩余分配同步投影。
func revoke(ctx context.Context, tx *ent.Tx, in Input) error {
	ids, err := openTargetIDs(ctx, tx, in)
	// 查询失败时不判断是否曾存在授权。
	if err != nil {
		return err
	}
	// 无当前或预约分配时，重复撤销按冲突处理。
	if len(ids) == 0 {
		return roles.ErrConflict
	}
	// 已有关闭集合直接批量更新，避免重复逐条查询。
	if err = closeIDs(ctx, tx, in, ids); err != nil {
		return err
	}
	return syncProjection(ctx, tx, in)
}
