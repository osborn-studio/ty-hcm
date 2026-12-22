// 目录变更后复用开账的主核算冲突规则。
package bookopening

import (
	"context"
	"go-wind-admin/app/admin/service/internal/bookrule"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"time"
)

// CheckTree 由目录事务调用，已截止的历史范围不按今天的树重算。
func CheckTree(ctx context.Context, db *ent.Client, id uint32) error {
	current, err := loadTree(ctx, db, id)
	if err != nil {
		return err
	}
	rows, err := db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(int64(id)), hcmbookorg.Or(
		hcmbookorg.ValidUntilIsNil(), hcmbookorg.ValidUntilGT(time.Now()))).All(ctx)
	if err != nil {
		return err
	}
	if bookrule.Check(current.mappings(rows)) != nil {
		return ErrConflict
	}
	return nil
}
