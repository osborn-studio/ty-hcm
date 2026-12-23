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

// QuestionnaireItem 问卷题目挂载表(sys_que_questionnaire_items)。
// ⚠️ 复用 SortOrder mixin 的 sort_order 列,不得再自定义 sort_order 字段(列冲突)。
// 问卷↔问题引用挂载,关系在 service 层组装,不靠 ent edges。
type QuestionnaireItem struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (QuestionnaireItem) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_que_questionnaire_items",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("问卷题目挂载表"),
	}
}

// Fields 业务字段(sort_order 由 mixin.SortOrder 提供,不在此声明)。
func (QuestionnaireItem) Fields() []ent.Field {
	return []ent.Field{
		// 所属问卷ID(关联 sys_que_questionnaires.id,删除问卷时 service 层级联清理)
		field.Uint32("questionnaire_id").
			Comment("所属问卷ID(关联sys_que_questionnaires.id)"),

		// 引用问题ID(RESTRICT + 引用态守卫保证不被违反)
		field.Uint32("problem_id").
			Comment("引用问题ID(RESTRICT,不冗余题干)"),

		// 本问卷内是否必答
		field.Bool("required").
			Default(false).
			Comment("本问卷内是否必答"),

		// 题干覆盖(仅本问卷生效)
		field.String("override_title").
			Optional().
			Nillable().
			Comment("题干覆盖(仅本问卷生效)"),

		// 配置覆盖(仅 weight/multiSelectAgg,不得覆盖选项 score)
		field.String("override_config").
			SchemaType(map[string]string{dialect.MySQL: "json", dialect.Postgres: "jsonb"}).
			Optional().
			Nillable().
			Comment("配置覆盖(仅weight/multiSelectAgg)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户/排序(复用 sort_order)。
func (QuestionnaireItem) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.SortOrder{},
	}
}

// Indexes 同问卷不重复挂载同一问题 + 按问卷取有序挂载列表。
func (QuestionnaireItem) Indexes() []ent.Index {
	return []ent.Index{
		// 同一问卷不重复挂载同一问题
		index.Fields("questionnaire_id", "problem_id").
			Unique().
			StorageKey("uix_sys_que_questionnaire_items_qp"),
		// 按问卷取有序挂载列表
		index.Fields("questionnaire_id", "sort_order").
			StorageKey("idx_sys_que_questionnaire_items_q_sort"),
	}
}
