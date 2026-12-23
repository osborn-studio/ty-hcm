package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// DeviceFile 设备端采集上传的原始检测文件元数据。
// 平台级资源：上传通道无租户上下文，不挂 TenantID（决议见实施计划 Task B1）。
type DeviceFile struct {
	ent.Schema
}

// Annotations 表注解：表名 dev_device_files，写入列注释
func (DeviceFile) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "dev_device_files"},
		entsql.WithComments(true),
		schema.Comment("设备文件表"),
	}
}

// Mixin 复用脚手架通用字段：id（自增 uint32）+ created_at/updated_at/deleted_at
func (DeviceFile) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
	}
}

// Fields 业务字段定义（值类型 + 默认值，简化解析回写）
func (DeviceFile) Fields() []ent.Field {
	return []ent.Field{
		field.String("file_name").Optional().Default("").MaxLen(255).Comment("原始文件名"),
		field.String("file_hash").MaxLen(64).Comment("文件内容 SHA-256，全局唯一，上传去重依据"),
		field.Uint64("file_size").Optional().Default(0).Comment("文件字节数"),
		field.String("device_name").Optional().Default("").MaxLen(100).Comment("来源设备名（按 API Key 归属）"),
		field.Time("file_modified_at").Optional().Comment("设备端文件修改时间"),
		field.String("storage_bucket").Optional().Default("").MaxLen(100).Comment("MinIO 桶名"),
		field.String("storage_key").Optional().Default("").MaxLen(255).Comment("MinIO 对象键"),
		field.String("patient_client_id").Optional().Default("").MaxLen(100).Comment("gnd 内 Actors.Client.Id，约定为受试者 HS 编号"),
		field.String("patient_name").Optional().Default("").MaxLen(100).Comment("gnd 内患者姓名（Last+First）"),
		field.String("patient_birth_date").Optional().Default("").MaxLen(50).Comment("gnd 内出生日期"),
		field.String("patient_gender").Optional().Default("").MaxLen(20).Comment("gnd 内性别"),
		field.String("session_namespaces").Optional().Default("").MaxLen(1000).Comment("Session 内出现的格式命名空间，逗号分隔"),
		field.String("status").Optional().Default("received").MaxLen(20).Comment("received/pending_assoc/associated/parse_failed"),
		field.String("parse_error").Optional().Default("").MaxLen(2000).Comment("解析失败原因"),
		field.Uint32("subject_record_id").Optional().Default(0).Comment("关联受试记录 ID，0=未关联"),
	}
}

// Edges 无实体关系（弱引用在业务层组装，项目惯例）
func (DeviceFile) Edges() []ent.Edge {
	return nil
}

// Indexes 索引：去重唯一索引 + 状态/患者编号查询索引
func (DeviceFile) Indexes() []ent.Index {
	return []ent.Index{
		// 上传去重依据（R5 服务端层，全局唯一）
		index.Fields("file_hash").Unique().StorageKey("uix_dev_device_file_hash"),
		// 待关联池过滤（DEV-05 列表按状态筛选）
		index.Fields("status").StorageKey("idx_dev_device_file_status"),
		// 同受试者文件归并 / 关联查询（R5 业务层归并、DEV-04）
		index.Fields("patient_client_id").StorageKey("idx_dev_device_file_client_id"),
	}
}
