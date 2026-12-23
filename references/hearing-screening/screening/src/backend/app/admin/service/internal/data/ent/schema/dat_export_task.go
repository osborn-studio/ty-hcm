package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// ExportTask 检测数据导出任务表(sys_dat_export_tasks)。
// DAT-04 异步导出的任务与产物元数据(设计 §2.2 表 4):
// 提交预检(行数≤50000/同用户进行中≤2)→ Asynq dat:export → xlsx 落 MinIO → 30 天清理。
// 下载授权:仅任务归属人(created_by)可下载。
type ExportTask struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (ExportTask) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_dat_export_tasks",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("检测数据导出任务表"),
	}
}

// Fields 业务字段。
func (ExportTask) Fields() []ent.Field {
	return []ent.Field{
		// 导出场次编码
		field.String("activity_code").
			NotEmpty().
			MaxLen(50).
			Comment("导出场次编码"),

		// 过滤/检索条件快照 JSON(worker 回放执行;写入须经 nillableJSON 归一,RR-JSON-01)。
		// ⚠️ ent 按 JSON 缩略词生成 Go 字段 FilterJSON,与 pb 的 FilterJson 名不匹配,
		// copier 按字段名精确匹配会静默丢字段(RR-MAP-01 同类)——copier tag 显式改名对齐(tst xml_mapping 先例)。
		field.String("filter_json").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			StructTag(`json:"filter_json,omitempty" copier:"FilterJson"`).
			Comment("过滤条件快照JSON"),

		// 任务状态
		field.Enum("status").
			NamedValues(
				"Pending", "PENDING",
				"Running", "RUNNING",
				"Succeeded", "SUCCEEDED",
				"Failed", "FAILED",
			).
			Default("PENDING").
			Comment("任务状态(PENDING/RUNNING/SUCCEEDED/FAILED)"),

		// 实际导出行数
		field.Uint32("row_count").
			Default(0).
			Comment("实际导出行数"),

		// MinIO 产物桶名
		field.String("storage_bucket").
			Optional().
			Default("").
			MaxLen(100).
			Comment("MinIO桶名"),

		// MinIO 产物对象键
		field.String("storage_key").
			Optional().
			Default("").
			MaxLen(255).
			Comment("MinIO对象键"),

		// 产物文件名:检测数据_{场次code}_{yyyyMMddHHmmss}.xlsx
		field.String("file_name").
			Optional().
			Default("").
			MaxLen(255).
			Comment("产物文件名"),

		// 失败原因(可读,支持重新发起)
		field.String("error_message").
			Optional().
			Default("").
			MaxLen(2000).
			Comment("失败原因"),

		// 完成时间(30 天清理判定基准)
		field.Time("finished_at").
			Optional().
			Nillable().
			Comment("完成时间(清理判定基准)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户。
func (ExportTask) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Edges 无实体关系。
func (ExportTask) Edges() []ent.Edge {
	return nil
}

// Indexes "进行中≤2"预检 + 租户维度。
func (ExportTask) Indexes() []ent.Index {
	return []ent.Index{
		// 同用户进行中任务预检(created_by 来自 OperatorID mixin)
		index.Fields("tenant_id", "created_by", "status").
			StorageKey("idx_dat_exports_tenant_creator"),
		// 租户维度聚合
		index.Fields("tenant_id").
			StorageKey("idx_dat_exports_tenant_id"),
	}
}
