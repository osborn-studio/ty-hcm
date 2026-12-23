package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// DeviceFileAction 设备文件内单个测量 Action 的解析结果
type DeviceFileAction struct {
	ent.Schema
}

// Annotations 表注解：表名 dev_device_file_actions，写入列注释
func (DeviceFileAction) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "dev_device_file_actions"},
		entsql.WithComments(true),
		schema.Comment("设备文件解析结果表"),
	}
}

// Mixin 复用脚手架通用字段：id（自增 uint32）+ created_at（解析结果只插不改，无需 updated_at）
func (DeviceFileAction) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.CreatedAt{},
	}
}

// Fields 业务字段定义
func (DeviceFileAction) Fields() []ent.Field {
	return []ent.Field{
		field.Uint32("device_file_id").Comment("所属设备文件 ID"),
		field.String("data_type").Optional().Default("").MaxLen(50).Comment("ActionId 的 DataType（如 Audiogram）"),
		field.String("format_namespace").Optional().Default("").MaxLen(100).Comment("Public 根元素命名空间（格式版本标识）"),
		field.String("category").Optional().Default("").MaxLen(30).Comment("audiogram/impedance/oae/rem/hit/video_otoscopy/speech_mapping/other_info/unknown"),
		field.String("description").Optional().Default("").MaxLen(255).Comment("ActionData 描述"),
		field.String("action_time").Optional().Default("").MaxLen(50).Comment("ActionId 的 DateTime 原文"),
		field.Text("parsed_json").Optional().Default("").Comment("解析结果 JSON：{generic: 通用结构, typed: 强类型抽取}"),
	}
}

// Edges 无实体关系（弱引用在业务层组装，项目惯例）
func (DeviceFileAction) Edges() []ent.Edge {
	return nil
}

// Indexes 索引：按文件查解析结果
func (DeviceFileAction) Indexes() []ent.Index {
	return []ent.Index{
		// 按文件查解析结果（ListActions / ReplaceActions）
		index.Fields("device_file_id").StorageKey("idx_dev_device_file_action_file"),
	}
}
