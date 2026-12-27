// 逐件核验使用本次查看凭据，不另立证据表或字段授权。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// Proof 由核验命令在自身事务内回查同一次查看，返回已展示记录编号。
// 授权、原件版本和记录阶段均在调用方已锁的事务内重建，旧凭据不能跨件或跨版使用。
func (r ViewRepo) Proof(ctx context.Context, tx *ent.Tx, q per.ViewRequest, key string) (int64, error) {
	if tx == nil || q.Route.Purpose != "VERIFY" || key == "" {
		return 0, errSecret
	}
	f, err := r.current(ctx, tx, q)
	if err != nil {
		return 0, ErrViewProof
	}
	_, p, err := f.find(q)
	if err != nil {
		return 0, ErrViewProof
	}
	// history 复核三段顺序、摘要和唯一性，跨件混用的键在此拒绝。
	seen, err := f.history(ctx, key)
	if err != nil || len(seen) != 1 || seen[viewTrace{p.file.ID, key}] != "VIEWED" {
		return 0, ErrViewProof
	}
	row, err := baseViews(tx, q.Route).Where(v.ReadKey(key), v.AssetID(p.file.ID), v.Phase("VIEWED")).Only(ctx)
	if err != nil || row.ID <= 0 || row.SetDigest == nil {
		return 0, ErrViewProof
	}
	return row.ID, nil
}
