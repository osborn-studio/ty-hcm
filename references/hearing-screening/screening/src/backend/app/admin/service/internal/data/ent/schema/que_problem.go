package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"github.com/tx7do/go-crud/entgo/mixin"
)

// Problem 问题库表(sys_que_problems)。
// 题目原子资产,被问卷引用后锚定保护(title/options/question_type 不可改)。
type Problem struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (Problem) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_que_problems",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("问题库表"),
	}
}

// Fields 业务字段(mixin 衍生 created_at/updated_by/tenant_id 等不在此时声明)。
func (Problem) Fields() []ent.Field {
	return []ent.Field{
		// 题干(锚点字段,被引用后不可改)
		field.String("title").
			NotEmpty().
			Comment("题干(锚点字段,被引用后不可改)"),

		// 题型枚举(锚点字段)
		field.Enum("question_type").
			NamedValues("Single", "SINGLE", "Multiple", "MULTIPLE", "Text", "TEXT", "Image", "IMAGE", "Composite", "COMPOSITE").
			Default("SINGLE").
			Comment("题型(锚点字段,被引用后不可改)"),

		// 选项列表(类型化 JSON,仅 SINGLE/MULTIPLE;锚点字段)
		field.JSON("options", []*questionnaireV1.ProblemOption{}).
			Optional().
			Comment("选项列表(仅SINGLE/MULTIPLE,锚点字段)"),

		// 题型配置(schemaless jsonb,Service 校验未知键)
		field.String("config").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			Comment("题型配置(JSON)"),

		// 参考图下载 URL(schemaless jsonb)
		field.String("reference_file_urls").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			Comment("参考图下载URL(JSON)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户/启用/排序/备注。
func (Problem) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.IsEnabled{},
		mixin.SortOrder{},
		mixin.Remark{},
	}
}

// Indexes 租户内按题型筛选/租户列表/启用态过滤。
func (Problem) Indexes() []ent.Index {
	return []ent.Index{
		// 租户内按题型筛选
		index.Fields("tenant_id", "question_type").
			StorageKey("idx_sys_que_problems_tenant_type"),
		// 租户列表
		index.Fields("tenant_id").
			StorageKey("idx_sys_que_problems_tenant_id"),
		// 启用态过滤
		index.Fields("is_enabled").
			StorageKey("idx_sys_que_problems_is_enabled"),
	}
}
