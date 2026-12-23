package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/tx7do/go-crud/entgo/mixin"
)

// ProblemTag 问题标签表(sys_que_problem_tags)。
// 标签字典,租户内 code 唯一。
type ProblemTag struct {
	ent.Schema
}

// Annotations 表名与注释注解。
func (ProblemTag) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{
			Table:     "sys_que_problem_tags",
			Charset:   "utf8mb4",
			Collation: "utf8mb4_bin",
		},
		entsql.WithComments(true),
		schema.Comment("问题标签表"),
	}
}

// Fields 业务字段。
func (ProblemTag) Fields() []ent.Field {
	return []ent.Field{
		// 标签名称
		field.String("name").
			NotEmpty().
			Comment("标签名称"),

		// 标签编码(建后不可改,租户内唯一,正则 ^[a-z0-9_-]+$)
		field.String("code").
			NotEmpty().
			Immutable().
			Comment("标签编码(建后不可改,租户内唯一)"),
	}
}

// Mixin 主键/时间审计/操作人/多租户/启用/排序。
func (ProblemTag) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.AutoIncrementId{},
		mixin.TimeAt{},
		mixin.OperatorID{},
		mixin.TenantID[uint32]{},
		mixin.IsEnabled{},
		mixin.SortOrder{},
	}
}

// Indexes 租户内 code 唯一 + 租户列表。
func (ProblemTag) Indexes() []ent.Index {
	return []ent.Index{
		// 租户内 code 唯一
		index.Fields("tenant_id", "code").
			Unique().
			StorageKey("uix_sys_que_problem_tags_tenant_code"),
		// 租户列表
		index.Fields("tenant_id").
			StorageKey("idx_sys_que_problem_tags_tenant_id"),
	}
}
