// 在外层办理事务内先锁企业，再读取同人、合拆双方和两公司涉及的所有单据。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// MatterReader 按锁序批量读取归根后的其他单据、相关工作及支援，不能使用预览缓存。
type MatterReader func(context.Context, *ent.Tx) ([]per.Matter, error)

// RecheckMatters 持锁至调用方事务结束。退名单和重核信号须在占位前处理，失败整单回滚。
func RecheckMatters(ctx context.Context, tx *ent.Tx, next per.Matter, load MatterReader) (per.MatterResult, error) {
	if tx == nil || load == nil || next.Tenant < 1 {
		return per.MatterResult{}, orgfacts.ErrInvalid
	}
	// 尚未建立的跨账套排他项也由企业锁保护，不能只锁已有记录。
	if _, err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(next.Tenant)).ForUpdate().Only(ctx); err != nil {
		return per.MatterResult{}, err
	}
	rows, err := load(ctx, tx)
	if err != nil {
		return per.MatterResult{}, err
	}
	return per.CheckMatters(next, rows)
}
