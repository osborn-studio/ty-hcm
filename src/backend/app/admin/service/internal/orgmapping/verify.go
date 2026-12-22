// 在组织写事务的统一快照中批量读取核算账套和已有映射。
package orgmapping

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
)

// Verify 由调用方传入已持有企业变更锁的事务客户端，数据库错误直接上抛。
func Verify(ctx context.Context, db *ent.Client, q Query) (int, error) {
	// 缺少企业、根、核准快照或客户端时不执行查询。
	if ctx == nil || db == nil || q.TenantID == 0 || q.Root == 0 || q.At.IsZero() {
		return 0, ErrConflict
	}
	tenant := int64(q.TenantID)
	// 不预先按组织筛选，避免无效或失效映射根被悄悄忽略。
	links, err := db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(tenant),
		hcmbookorg.Or(hcmbookorg.ValidUntilIsNil(), hcmbookorg.ValidUntilGT(q.At))).All(ctx)
	// 映射加载失败不能视为无映射。
	if err != nil {
		return 0, err
	}
	// 一次读取本企业账套，校验每一份映射是否具备有效来源。
	books, err := db.HcmBook.Query().Where(hcmbook.TenantID(tenant)).All(ctx)
	// 长期有效及预约映射均依赖账套状态。
	if err != nil {
		return 0, err
	}
	return Check(q, links, books)
}
