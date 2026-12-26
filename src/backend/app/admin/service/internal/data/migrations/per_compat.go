// 目标 Ent 只保留切片唯一键。扩展阶段从独立副本还原旧键，不改进程共享元数据。
package migrations

import (
	"context"
	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// CreatePERCompatible 仅供冻结扩展或隔离旧版夹具，切换完成后不得调用。
func CreatePERCompatible(ctx context.Context, sc *migrate.Schema, opts ...schema.MigrateOption) error {
	tables, err := schema.CopyTables(migrate.Tables)
	if err != nil {
		return err
	}
	if !restoreSeatKey(tables) {
		return errPERGate
	}
	return migrate.Create(ctx, sc, tables, opts...)
}

// restoreSeatKey 只裁剪目标键的末列，生成定义漂移时拒绝继续。
func restoreSeatKey(tables []*schema.Table) bool {
	for _, table := range tables {
		if table.Name != "hcm_per_seat" {
			continue
		}
		return trimSeatIndex(table)
	}
	return false
}

// trimSeatIndex 必须完整匹配四列键，不能裁剪同名的未知索引。
func trimSeatIndex(table *schema.Table) bool {
	for _, idx := range table.Indexes {
		if idx.Name != "ux_per_seat_revision" {
			continue
		}
		c := idx.Columns
		if !idx.Unique || len(c) != 4 || c[0].Name != "tenant_id" || c[1].Name != "revision_id" ||
			c[2].Name != "segment_no" || c[3].Name != "slice_no" {
			return false
		}
		// 仅改变独立副本中的列序。
		idx.Columns = c[:3:3]
		return true
	}
	return false
}
