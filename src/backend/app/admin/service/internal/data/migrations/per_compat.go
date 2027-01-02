// 兼容扩展从独立副本还原旧索引，不改生成模型的共享元数据。
package migrations

import (
	"context"
	"slices"

	"entgo.io/ent/dialect/sql/schema"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// CreatePERCompatible 仅供冻结扩展或隔离旧版夹具，切换完成后不得调用。
func CreatePERCompatible(ctx context.Context, sc *migrate.Schema, opts ...schema.MigrateOption) error {
	tables, err := schema.CopyTables(migrate.Tables)
	if err != nil {
		return err
	}
	if !restoreCompatibleIndexes(tables) {
		return errPERGate
	}
	return migrate.Create(ctx, sc, withoutAgentToken(tables), opts...)
}

// withoutAgentToken 个人令牌表只由保护阶段的固定脚本建立，兼容库的已核准目录不变。
func withoutAgentToken(tables []*schema.Table) []*schema.Table {
	return slices.DeleteFunc(tables, func(table *schema.Table) bool { return table.Name == "hcm_agent_token" })
}

// restoreCompatibleIndexes 兼容库只含三列席位键，查版索引留待受控升级。
func restoreCompatibleIndexes(tables []*schema.Table) bool {
	var seat, secret bool
	for _, table := range tables {
		switch table.Name {
		case "hcm_per_seat":
			seat = trimSeatIndex(table)
		case "hcm_per_secret":
			secret = trimSecretIndex(table)
		}
	}
	return seat && secret
}

// trimSecretIndex 仅从独立副本移除本次查版索引，拒绝同名异义的模型。
func trimSecretIndex(table *schema.Table) bool {
	for i, idx := range table.Indexes {
		if idx.Name != "ix_per_secret_key_version" {
			continue
		}
		// 旧索引顺序与定义都不改变。
		c := idx.Columns
		if idx.Unique || len(c) != 3 || c[0].Name != "tenant_id" || c[1].Name != "item" || c[2].Name != "key_version" {
			return false
		}
		table.Indexes = slices.Delete(table.Indexes, i, i+1)
		return true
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
