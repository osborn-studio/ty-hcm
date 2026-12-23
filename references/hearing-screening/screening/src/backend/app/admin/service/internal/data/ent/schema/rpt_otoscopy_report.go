package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// RptOtoscopyReport 耳镜 PDF 报告存档表(sys_rpt_otoscopy_reports,计划 203834 任务 0007)。
// 医生端上传的耳镜检查 PDF 原件存档;报告生成时取同一受试记录**最新一份**追加到 PDF 末尾(任务 0008)。
// ⚠️ 一个受试者允许多份(重传不覆盖,保留留痕),读取按 created_at 倒序取首条;
// 关系(subject_id)在 service 层组装,不建 ent edges(对齐 RPT/DAT 范式);
// tenant_id 由 service 显式写入。
type RptOtoscopyReport struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (RptOtoscopyReport) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_rpt_otoscopy_reports",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("耳镜PDF报告存档表"),
	}
}

// Fields 业务字段。
func (RptOtoscopyReport) Fields() []ent.Field {
	return []ent.Field{
		// 受试记录 ID(逻辑 FK→sys_dat_subjects.id)
		field.Uint32("subject_id").
			Comment("受试记录ID(逻辑FK→sys_dat_subjects.id)"),

		// 对象存储桶名
		field.String("bucket").
			NotEmpty().
			MaxLen(100).
			Comment("对象存储桶名"),

		// 对象键(桶内路径)
		field.String("object_key").
			NotEmpty().
			MaxLen(500).
			Comment("对象键(桶内路径)"),

		// 原始文件名(展示用,不参与寻址)
		field.String("file_name").
			MaxLen(255).
			Comment("原始文件名(展示用)"),

		// 文件字节数(上限校验与体积预估)
		field.Int64("file_size").
			Default(0).
			Comment("文件字节数"),

		// 页数(上传时解析;解析失败置 0,仅供合并前体积预估参考)
		field.Int32("page_count").
			Default(0).
			Comment("PDF页数(解析失败为0)"),

		// 上传人(医生 user_id)
		field.Uint32("uploaded_by").
			Default(0).
			Comment("上传人用户ID"),
	}
}

// Mixin 主键/时间审计/操作人/多租户(对齐 RptReport)。
func (RptOtoscopyReport) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
	}
}

// Edges 无实体关系(逻辑 FK service 层组装)。
func (RptOtoscopyReport) Edges() []ent.Edge {
	return nil
}

// Indexes 取「某受试者最新一份」的查询路径。
func (RptOtoscopyReport) Indexes() []ent.Index {
	return []ent.Index{
		// 按受试记录取最新一份(报告生成时的唯一读路径)与历史列表
		index.Fields("subject_id", "created_at").
			StorageKey("idx_rpt_otoscopy_subject_created"),
	}
}
