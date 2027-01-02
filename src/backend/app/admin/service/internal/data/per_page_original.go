// 名册上的原件入口与单件查看共用保留判定，只回答能不能看，不取文件内容。
package data

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// OpenOriginals 返回此刻仍可查看的原件。依据不全时只收起入口，原因由单件查看给出。
func (r SecretRepo) OpenOriginals(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) (map[int64]bool, error) {
	open := map[int64]bool{}
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(ids...), s.Item("ASSET")).Order(s.ByID()).ForShare().All(ctx)
	if err != nil || len(rows) == 0 {
		return open, err
	}
	// 列表允许逐件略过，满期、暂缓和混件未拆清都不进入结果。
	batch, err := r.pageUses(ctx, tx, rows)
	if errors.Is(err, errSecret) {
		return open, nil
	}
	for id := range batch {
		open[id] = true
	}
	return open, err
}
